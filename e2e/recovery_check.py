"""W4.5 backup and restore rehearsal against a server from start.sh, with a
repeating series, reminders and attendees (schema 6) alongside the single events.

Usage: python3 -I recovery_check.py <name> <port> [schema5-bundle current-bundle]

1. Takes a pg_dump of the dancecard_* tables while another user is creating
   events, restores it into a scratch database and checks it's consistent.
2. Takes a quiet dump, simulates losing the tables, restores them the way
   docs/recovery.md describes, and checks the calendar comes back identical
   and editable.
Prints one line per check: PASS/FAIL.
"""
import json
import datetime
import os
import re
import subprocess
import sys
import threading
import urllib.error
import urllib.request

name, port = sys.argv[1], sys.argv[2]
here = os.path.dirname(os.path.abspath(__file__))
base = f"http://127.0.0.1:{port}"
creds = dict(line.split() for line in open(os.path.join(here, f"{name}-users.txt")))
db = f"{name}-db"
tokens = {}
results = []
with open(os.path.join(here, "../server/calendar/store_sql.go")) as source:
    expected_schema = int(re.search(r"const SQLSchemaVersion = (\d+)", source.read()).group(1))
# docs/recovery.md's drop step; IF EXISTS also covers schema 1.
DROP_ALL = "DROP TABLE IF EXISTS dancecard_attendee_invitations_sent, dancecard_attendee_notices, dancecard_reminder_recipient_sends, dancecard_responses, dancecard_invitations, dancecard_reminder_sends, dancecard_reminders, dancecard_occurrence_months, dancecard_occurrences, dancecard_series, dancecard_event_months, dancecard_events, dancecard_channels, dancecard_calendar_preferences, dancecard_calendars, dancecard_schema; DROP FUNCTION IF EXISTS dancecard_guard_attendee_rollback()"


def call(user, method, path, body=None):
    if path.startswith("/plugin2"):
        url = base + f"/plugins/dev.hialt.dancecard/api/v2{path[8:]}"
    elif path.startswith("/plugin"):
        url = base + f"/plugins/dev.hialt.dancecard/api/v1{path[7:]}"
    else:
        url = base + f"/api/v4{path}"
    headers = {"Content-Type": "application/json", "Authorization": f"Bearer {token(user)}"}
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(url, data=data, method=method, headers=headers)
    try:
        with urllib.request.urlopen(req) as resp:
            raw = resp.read()
            return resp.status, json.loads(raw) if raw else None
    except urllib.error.HTTPError as err:
        return err.code, None


def token(user):
    if user not in tokens:
        req = urllib.request.Request(base + "/api/v4/users/login", method="POST",
                                     data=json.dumps({"login_id": user, "password": creds[user]}).encode(),
                                     headers={"Content-Type": "application/json"})
        with urllib.request.urlopen(req) as resp:
            tokens[user] = resp.headers["Token"]
    return tokens[user]


def check(label, ok, detail=""):
    results.append(bool(ok))
    print(f"{'PASS' if ok else 'FAIL'}  {label}{'  ' + detail if detail and not ok else ''}")


def sh(*args):
    return subprocess.run(args, check=True, capture_output=True, text=True).stdout


def psql(sql, database="mattermost"):
    return sh("docker", "exec", db, "psql", "-U", "mmuser", "-d", database, "-tAc", sql).strip()


def mmctl(*args):
    return sh("docker", "exec", f"{name}-mm", "mmctl", "--local", *args)


def event(title, day, hour):
    return {"title": title, "description": "", "location": "", "all_day": False,
            "start_time": f"2026-12-{day:02d}T{hour:02d}:00:00Z", "end_time": f"2026-12-{day:02d}T{hour + 1:02d}:00:00Z",
            "time_zone": "UTC"}


def listing(channel):
    status, events = call("alice", "GET", f"/plugin/channels/{channel}/events?start_date=2026-11-29&end_date=2027-01-10&time_zone=UTC")
    return status, sorted(events or [], key=lambda e: e["id"])


def listing2(channel):
    status, events = call("alice", "GET", f"/plugin2/channels/{channel}/events?start_date=2026-11-29&end_date=2027-01-10&time_zone=UTC")
    return status, sorted(events or [], key=lambda e: e["id"])


def mutate(series_id, body):
    return call("alice", "POST", f"/plugin2/series/{series_id}/mutations", body)[0]



def install(bundle, old=False):
    sh("docker", "cp", os.path.abspath(bundle), f"{name}-mm:/tmp/recovery-plugin.tar.gz")
    result = subprocess.run(["docker", "exec", f"{name}-mm", "mmctl", "--local", "plugin", "add", "--force", "/tmp/recovery-plugin.tar.gz"], capture_output=True, text=True)
    if not old:
        result.check_returncode()

def fixture_send(table, columns, values, reminder_id):
    if int(psql("SELECT version FROM dancecard_schema")) >= 6:
        columns += ",calendar_id"
        values += f",(SELECT calendar_id FROM dancecard_reminders WHERE id='{reminder_id}')"
    psql(f"INSERT INTO {table} ({columns}) VALUES ({values})")

config = call("tester", "GET", "/config")[1]
config["PluginSettings"].setdefault("Plugins", {}).setdefault("dev.hialt.dancecard", {})["EnableReminders"] = True
assert call("tester", "PUT", "/config", config)[0] == 200

planning = call("tester", "GET", "/teams/name/dancecard/channels/name/planning")[1]["id"]
for day in range(1, 6):
    status, created = call("alice", "POST", f"/plugin/channels/{planning}/events", event(f"Before backup {day}", day, 15))
    assert status == 201, status
edited = dict(created, title="Edited before backup")
status, edited = call("alice", "PUT", f"/plugin/events/{created['id']}", {**edited, "updated_at": created["updated_at"]})
check("setup: events created and one edited", status == 200)
status, series = call("alice", "POST", f"/plugin2/channels/{planning}/series", {
    "title": "Daily sync", "rrule": "FREQ=DAILY;COUNT=5",
    "schedule": {"all_day": False, "start_local": "2026-12-01T08:00:00", "time_zone": "UTC", "duration_seconds": 900}})
setup = status == 201
setup = setup and mutate(series["id"], {"action": "update", "scope": "this", "occurrence_key": "2026-12-02", "expected_series_revision": 1, "changes": {"location": "Room 2"}}) == 200
setup = setup and mutate(series["id"], {"action": "delete", "scope": "this", "occurrence_key": "2026-12-03", "expected_series_revision": 2}) == 200
check("setup: series created with an override and a cancellation", setup)

status, single_reminder = call("alice", "POST", f"/plugin2/events/{edited['id']}/reminders", {"kind": "personal", "offset_minutes": 15})
assert status == 201, status
status, series_reminder = call("alice", "POST", f"/plugin2/series/{series['id']}/reminders", {"kind": "personal", "offset_minutes": 0})
assert status == 201, status
# Historical metadata fixture only: no message is sent by this rehearsal.
fixture_send("dancecard_reminder_sends", "reminder_id,occurrence_key,fire_at,status,reason_code",
             f"'{single_reminder['reminder']['id']}', '', '2026-01-01T00:00:00Z', 'missed', 'recovery_fixture'", single_reminder['reminder']['id'])
check("setup: single/series reminders and a send-history fixture saved", True)


# Attendee rows use only plugin target IDs and authenticated actors.
bob_id = call("tester", "GET", "/users/username/bob")[1]["id"]
assert call("alice", "POST", f"/plugin2/events/{edited['id']}/invitations", {"user_ids": [bob_id]})[0] == 200
assert call("bob", "POST", f"/plugin2/events/{edited['id']}/response", {"response": "yes"})[0] == 200
assert call("bob", "POST", f"/plugin2/series/{series['id']}/response", {"response": "maybe"})[0] == 200
occurrence = next(e for e in listing2(planning)[1] if e.get("series_id") == series["id"] and e["occurrence_key"] == "2026-12-02")
assert call("bob", "POST", f"/plugin2/events/{occurrence['id']}/response", {"response": "no"})[0] == 200
edited = call("alice", "GET", f"/plugin/events/{edited['id']}")[1]
attendee_paths = [f"/plugin2/events/{edited['id']}/attendees", f"/plugin2/series/{series['id']}/attendees", f"/plugin2/events/{occurrence['id']}/attendees"]
check("setup: single invitation, series answer and occurrence override saved", True)


status, going = call("alice", "POST", f"/plugin2/events/{edited['id']}/reminders", {"kind": "channel", "audience": "going", "offset_minutes": 0})
assert status == 201, status
edited = call("alice", "GET", f"/plugin/events/{edited['id']}")[1]
fixture_send("dancecard_reminder_recipient_sends", "reminder_id,occurrence_key,fire_at,recipient_id,status,reason_code",
             f"'{going['reminder']['id']}', '', '2026-01-01T00:00:00Z', '{bob_id}', 'missed', 'recovery_fixture'", going['reminder']['id'])
config = call("tester", "GET", "/config")[1]
config["PluginSettings"].setdefault("Plugins", {}).setdefault("dev.hialt.dancecard", {})["EnableReminders"] = False
assert call("tester", "PUT", "/config", config)[0] == 200

def delivery_rows():
    tables = ["dancecard_reminders", "dancecard_attendee_invitations_sent", "dancecard_attendee_notices", "dancecard_reminder_recipient_sends"]
    return [psql(f"SELECT COALESCE(json_agg(t ORDER BY row_to_json(t)::text)::text,'[]') FROM {table} t") for table in tables]

# Table-only pg_dump does not include the trigger function dependency.
guard_definition = psql("SELECT pg_get_functiondef('dancecard_guard_attendee_rollback()'::regprocedure)")

# For a complete 5→6 rehearsal, start.sh installs the schema-5 bundle. Seed it
# first, disable delivery and preserve the exact pre-upgrade state for rollback.
pre_upgrade = None
if len(sys.argv) == 5:
    check("upgrade: fixture starts at schema 5", psql("SELECT version FROM dancecard_schema") == "5")
    mmctl("plugin", "disable", "dev.hialt.dancecard")
    sh("docker", "exec", db, "pg_dump", "-U", "mmuser", "-d", "mattermost", "-Fc", "-t", "dancecard_*", "-f", "/tmp/pre-upgrade.dump")
    pre_upgrade = {"delivery": delivery_rows()}
    # Read APIs are unavailable while disabled; capture the SQL definitions too.
    pre_upgrade["objects"] = psql("SELECT jsonb_agg(x ORDER BY x.id)::text FROM (SELECT id,revision,data FROM dancecard_events UNION ALL SELECT id,revision,data FROM dancecard_series) x")
    install(sys.argv[4])
    mmctl("plugin", "enable", "dev.hialt.dancecard")
    check("upgrade: schema 6 reader floor committed", psql("SELECT version||':'||readable_from FROM dancecard_schema") == "6:6")
    check("upgrade: channel object IDs, revisions and JSON unchanged", psql("SELECT jsonb_agg(x ORDER BY x.id)::text FROM (SELECT id,revision,data FROM dancecard_events UNION ALL SELECT id,revision,data FROM dancecard_series) x") == pre_upgrade["objects"])

# 1. A dump taken during writes restores to a consistent snapshot.
stop = threading.Event()
written = []


def writer():
    day = 10
    while not stop.is_set():
        if call("bob", "POST", f"/plugin/channels/{planning}/events", event(f"During backup {day}", 10 + day % 15, 9))[0] == 201:
            written.append(day)
        day += 1


baseline = int(psql("SELECT count(*) FROM dancecard_events"))
thread = threading.Thread(target=writer)
thread.start()
sh("docker", "exec", db, "pg_dump", "-U", "mmuser", "-d", "mattermost", "-Fc", "-t", "dancecard_*", "-f", "/tmp/live.dump")
stop.set()
thread.join()
psql("DROP DATABASE IF EXISTS dancecard_restore_check")
psql("CREATE DATABASE dancecard_restore_check")
psql(guard_definition, "dancecard_restore_check")
sh("docker", "exec", db, "pg_restore", "-U", "mmuser", "-d", "dancecard_restore_check", "/tmp/live.dump")
restored = int(psql("SELECT count(*) FROM dancecard_events", "dancecard_restore_check"))
check("live dump: concurrent writes were happening", len(written) > 0, f"{len(written)} writes")
check("live dump: restored rows are a snapshot between before and after", baseline <= restored <= baseline + len(written), f"{baseline} <= {restored} <= {baseline + len(written)}")
check("live dump: every event has its month rows",
      psql("SELECT count(*) FROM dancecard_events e WHERE NOT EXISTS (SELECT 1 FROM dancecard_event_months m WHERE m.event_id = e.id)", "dancecard_restore_check") == "0")
check("live dump: every month row has its event, in its event's channel",
      psql("SELECT count(*) FROM dancecard_event_months m LEFT JOIN dancecard_events e ON e.id = m.event_id WHERE e.id IS NULL OR e.channel_id <> m.channel_id", "dancecard_restore_check") == "0")
check("live dump: every occurrence has its series, in its series' channel",
      psql("SELECT count(*) FROM dancecard_occurrences o LEFT JOIN dancecard_series s ON s.id = o.series_id WHERE s.id IS NULL OR s.channel_id <> o.channel_id", "dancecard_restore_check") == "0")
check("live dump: visible occurrences have month rows and cancelled ones don't",
      psql("SELECT count(*) FROM dancecard_occurrences o WHERE (o.kind <> 'cancelled') <> EXISTS (SELECT 1 FROM dancecard_occurrence_months m WHERE m.occurrence_id = o.id)", "dancecard_restore_check") == "0")
check("live dump: the series and its exceptions are there",
      psql(f"SELECT revision || ':' || (SELECT string_agg(kind, ',' ORDER BY position) FROM dancecard_occurrences WHERE series_id = s.id) FROM dancecard_series s WHERE id = '{series['id']}'", "dancecard_restore_check")
      == "3:generated,override,cancelled,generated,generated")
check("live dump: schema version recorded", psql("SELECT version FROM dancecard_schema", "dancecard_restore_check") == str(expected_schema))
check("live dump: reminders retain their targets and channels",
      psql("SELECT count(*) FROM dancecard_reminders r LEFT JOIN dancecard_events e ON e.id=r.event_id LEFT JOIN dancecard_series s ON s.id=r.series_id WHERE COALESCE(e.channel_id,s.channel_id,'')<>r.channel_id", "dancecard_restore_check") == "0")
check("live dump: sends retain their reminder",
      psql("SELECT count(*) FROM dancecard_reminder_sends s LEFT JOIN dancecard_reminders r ON r.id=s.reminder_id WHERE r.id IS NULL", "dancecard_restore_check") == "0")
check("live dump: attendee rows retain their targets",
      psql("SELECT count(*) FROM dancecard_responses r LEFT JOIN dancecard_events e ON e.id=r.event_id LEFT JOIN dancecard_series s ON s.id=r.series_id LEFT JOIN dancecard_occurrences o ON o.id=r.occurrence_id WHERE (r.event_id IS NOT NULL AND e.id IS NULL) OR (r.series_id IS NOT NULL AND s.id IS NULL) OR (r.occurrence_id IS NOT NULL AND (o.id IS NULL OR o.series_id<>r.series_id))", "dancecard_restore_check") == "0")
check("live dump: invitations retain their targets",
      psql("SELECT count(*) FROM dancecard_invitations i LEFT JOIN dancecard_events e ON e.id=i.event_id LEFT JOIN dancecard_series s ON s.id=i.series_id WHERE e.id IS NULL AND s.id IS NULL", "dancecard_restore_check") == "0")
for table in ["dancecard_events", "dancecard_series", "dancecard_occurrences", "dancecard_event_months", "dancecard_occurrence_months", "dancecard_reminders", "dancecard_invitations", "dancecard_responses", "dancecard_attendee_invitations_sent"]:
    check(f"live dump: {table} calendar ownership", psql(f"SELECT count(*) FROM {table} x LEFT JOIN dancecard_calendars c ON c.id=x.calendar_id WHERE c.id IS NULL", "dancecard_restore_check") == "0")
for table in ["dancecard_reminder_sends", "dancecard_reminder_recipient_sends"]:
    check(f"live dump: {table} parent calendar", psql(f"SELECT count(*) FROM {table} s JOIN dancecard_reminders r ON r.id=s.reminder_id WHERE s.calendar_id<>r.calendar_id", "dancecard_restore_check") == "0")
psql("DROP DATABASE dancecard_restore_check")

# 2. Quiet backup, simulated loss and restore on the live server.
sh("docker", "exec", db, "pg_dump", "-U", "mmuser", "-d", "mattermost", "-Fc", "-t", "dancecard_*", "-f", "/tmp/quiet.dump")
reminder_paths = [f"/plugin2/events/{edited['id']}/reminders", f"/plugin2/series/{series['id']}/reminders"]
before_reminders = [call("alice", "GET", path)[1] for path in reminder_paths]
before_attendees = [call("alice", "GET", path)[1] for path in attendee_paths]
before_delivery = delivery_rows()
before_sends = psql("SELECT COALESCE(json_agg(s ORDER BY reminder_id,occurrence_key,fire_at)::text,'[]') FROM dancecard_reminder_sends s")
status, before = listing(planning)
check("quiet dump: calendar readable before the loss", status == 200 and len(before) > 0)
status, before2 = listing2(planning)
check("quiet dump: v2 calendar shows four occurrences", status == 200 and sum(1 for e in before2 if e.get("series_id") == series["id"]) == 4)
mmctl("plugin", "disable", "dev.hialt.dancecard")
psql(DROP_ALL)
mmctl("plugin", "enable", "dev.hialt.dancecard")
status, empty = listing(planning)
check("loss: a re-enabled plugin starts an empty schema", status == 200 and empty == [])
mmctl("plugin", "disable", "dev.hialt.dancecard")
psql(DROP_ALL)
psql(guard_definition)
sh("docker", "exec", db, "pg_restore", "-U", "mmuser", "-d", "mattermost", "/tmp/quiet.dump")
mmctl("plugin", "enable", "dev.hialt.dancecard")
status, after = listing(planning)
check("restore: the calendar matches the backup exactly", status == 200 and after == before,
      f"{len(after)} vs {len(before)} events")
status, after2 = listing2(planning)
check("restore: the v2 calendar, occurrences included, matches the backup exactly", status == 200 and after2 == before2,
      f"{len(after2)} vs {len(before2)} events")
check("restore: reminder definitions and due times match the backup", [call("alice", "GET", path)[1] for path in reminder_paths] == before_reminders)
check("restore: invitations and effective answers match the backup", [call("alice", "GET", path)[1] for path in attendee_paths] == before_attendees)
check("restore: send history matches the backup", psql("SELECT COALESCE(json_agg(s ORDER BY reminder_id,occurrence_key,fire_at)::text,'[]') FROM dancecard_reminder_sends s") == before_sends)
check("restore: a stale series revision is still rejected", mutate(series["id"], {"action": "delete", "scope": "this", "occurrence_key": "2026-12-04", "expected_series_revision": 2}) == 409)
check("restore: series edits continue from the restored revision", mutate(series["id"], {"action": "restore", "scope": "this", "occurrence_key": "2026-12-03", "expected_series_revision": 3}) == 200)
status, _ = call("alice", "PUT", f"/plugin/events/{edited['id']}", {**edited, "title": "Stale", "updated_at": created["updated_at"]})
check("restore: a stale edit is still rejected", status == 409)
status, _ = call("alice", "PUT", f"/plugin/events/{edited['id']}", {**edited, "title": "Edited after restore"})
check("restore: editing continues from the restored revision", status == 200)
check("restore: new events can be created", call("alice", "POST", f"/plugin/channels/{planning}/events", event("After restore", 6, 15))[0] == 201)
own = next(e for e in before if e["creator_id"] == edited["creator_id"] and e["id"] != edited["id"])
check("restore: events can be deleted", call("alice", "DELETE", f"/plugin/events/{own['id']}")[0] == 204)

check("restore: audience and delivery queues/history match", delivery_rows() == before_delivery)

# Schema 6 refuses schema-5 delivery code: ownership is security-sensitive.
if len(sys.argv) == 5:

    retained = psql("SELECT row_to_json(s)::text FROM dancecard_schema s")
    retained_delivery = delivery_rows()
    rollback_started = datetime.datetime.now(datetime.timezone.utc).isoformat()
    install(sys.argv[3], old=True)
    activation = subprocess.run(["docker", "exec", f"{name}-mm", "mmctl", "--local", "plugin", "enable", "dev.hialt.dancecard"], capture_output=True, text=True)
    logs = sh("docker", "logs", "--since", rollback_started, f"{name}-mm")
    check("rollback: refusal reports incompatible schema", f"calendar schema version {expected_schema} is newer than this plugin supports" in logs)
    # Upload can succeed even when activation refuses the incompatible schema.
    check("rollback: v0.3.1 schema-5 plugin refuses activation", call("alice", "GET", attendee_paths[0])[0] != 200)
    check("rollback: schema metadata is untouched", psql("SELECT row_to_json(s)::text FROM dancecard_schema s") == retained)
    check("rollback: delivery definitions and histories untouched", delivery_rows() == retained_delivery)
    install(sys.argv[4])
    mmctl("plugin", "enable", "dev.hialt.dancecard")
    check("re-upgrade: current reader activates without restore", call("alice", "GET", attendee_paths[0])[0] == 200)
    check("re-upgrade: Attending audience and delivery history preserved", delivery_rows() == retained_delivery)
    check("re-upgrade: effective occurrence answer preserved", call("alice", "GET", attendee_paths[2])[1]["counts"]["no"] == 1)

    # Explicitly restore the pre-upgrade backup on this disposable fixture.
    # All later fixture writes are deliberately discarded, as D-51 requires.
    mmctl("plugin", "disable", "dev.hialt.dancecard")
    psql(DROP_ALL)
    psql(guard_definition)
    sh("docker", "exec", db, "pg_restore", "-U", "mmuser", "-d", "mattermost", "/tmp/pre-upgrade.dump")
    install(sys.argv[3])
    mmctl("plugin", "enable", "dev.hialt.dancecard")
    check("restore rollback: schema-5 plugin activates", call("alice", "GET", attendee_paths[0])[0] == 200)
    check("restore rollback: schema is 5:5", psql("SELECT version||':'||readable_from FROM dancecard_schema") == "5:5")
    check("restore rollback: exact pre-upgrade delivery state", delivery_rows() == pre_upgrade["delivery"])
    check("restore rollback: exact pre-upgrade objects", psql("SELECT jsonb_agg(x ORDER BY x.id)::text FROM (SELECT id,revision,data FROM dancecard_events UNION ALL SELECT id,revision,data FROM dancecard_series) x") == pre_upgrade["objects"])
    install(sys.argv[4])
    mmctl("plugin", "enable", "dev.hialt.dancecard")
    check("restore re-upgrade: schema 6 activates", psql("SELECT version||':'||readable_from FROM dancecard_schema") == "6:6" and call("alice", "GET", attendee_paths[0])[0] == 200)
    check("restore re-upgrade: channel objects unchanged", psql("SELECT jsonb_agg(x ORDER BY x.id)::text FROM (SELECT id,revision,data FROM dancecard_events UNION ALL SELECT id,revision,data FROM dancecard_series) x") == pre_upgrade["objects"])

print(f"\n{name}: {sum(results)}/{len(results)} passed")
sys.exit(0 if all(results) else 1)
