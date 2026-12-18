"""W3.2 API checks against a seeded server (see start.sh).

Usage: python3 -I api_matrix.py <name> <port>
Prints one line per check: PASS/FAIL, expected and actual status.
"""
import json
import os
import sys
import urllib.error
import urllib.request

name, port = sys.argv[1], sys.argv[2]
here = os.path.dirname(os.path.abspath(__file__))
base = f"http://127.0.0.1:{port}"
creds = dict(line.split() for line in open(os.path.join(here, f"{name}-users.txt")))
tokens = {}
results = []


def call(user, method, path, body=None):
    url = base + (f"/plugins/dev.hialt.dancecard/api/v1{path[7:]}" if path.startswith("/plugin") else f"/api/v4{path}")
    headers = {"Content-Type": "application/json"}
    if user:
        headers["Authorization"] = f"Bearer {token(user)}"
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(url, data=data, method=method, headers=headers)
    try:
        with urllib.request.urlopen(req) as resp:
            raw = resp.read()
            return resp.status, json.loads(raw) if raw else None
    except urllib.error.HTTPError as err:
        raw = err.read()
        try:
            return err.code, json.loads(raw)
        except ValueError:
            return err.code, raw.decode(errors="replace")


def token(user):
    if user not in tokens:
        req = urllib.request.Request(base + "/api/v4/users/login", method="POST",
                                     data=json.dumps({"login_id": user, "password": creds[user]}).encode(),
                                     headers={"Content-Type": "application/json"})
        with urllib.request.urlopen(req) as resp:
            tokens[user] = resp.headers["Token"]
    return tokens[user]


def check(label, want, got, detail=""):
    ok = got == want
    results.append(ok)
    print(f"{'PASS' if ok else 'FAIL'}  {label}: want {want}, got {got}{'  ' + detail if detail and not ok else ''}")


def channel(n):
    return call("tester", "GET", f"/teams/name/dancecard/channels/name/{n}")[1]["id"]


def timed(title, hour):
    return {"title": title, "description": "", "location": "", "all_day": False,
            "start_time": f"2026-12-01T{hour:02d}:05:00Z", "end_time": f"2026-12-01T{hour + 1:02d}:00:00Z",
            "time_zone": "America/Denver"}


def create(user, channel_id, title, hour=17):
    return call(user, "POST", f"/plugin/channels/{channel_id}/events", timed(title, hour))


def update(user, event, updated_at=None, **changes):
    body = {k: event[k] for k in ("title", "description", "location", "all_day", "start_time", "end_time", "time_zone")}
    body.update(changes)
    body["updated_at"] = event["updated_at"] if updated_at is None else updated_at
    return call(user, "PUT", f"/plugin/events/{event['id']}", body)


ids = {u: call(u, "GET", "/users/me")[1]["id"] for u in creds}
planning, secret, oldnews = channel("planning"), channel("secret"), channel("oldnews")
rng = "start_date=2026-12-01&end_date=2026-12-02&time_zone=America/Denver"

# Public channel: everyone reads; only the creator or a channel admin changes.
check("no session gets 401", 401, call(None, "GET", f"/plugin/channels/{planning}/events?{rng}")[0])
status, event = create("alice", planning, "Planning review")
check("member creates in a public channel", 201, status, str(event))
check("other member reads it", 200, call("bob", "GET", f"/plugin/events/{event['id']}")[0])
status, listed = call("bob", "GET", f"/plugin/channels/{planning}/events?{rng}")
check("other member lists it", True, status == 200 and any(e["id"] == event["id"] for e in listed))
check("other member can't edit", 403, update("bob", event, title="Hijacked")[0])
check("other member can't delete", 403, call("bob", "DELETE", f"/plugin/events/{event['id']}")[0])
check("creator's stale edit gets 409", 409, update("alice", event, updated_at=event["updated_at"] - 1)[0])
status, edited = update("alice", event, title="Planning review (moved)")
check("creator edits", 200, status)
status, edited = update("tester", edited, location="Room 4")
check("channel admin edits another's event", 200, status)
check("blank title gets title_required", (400, "title_required"),
      (lambda r: (r[0], (r[1] or {}).get("code")))(call("alice", "POST", f"/plugin/channels/{planning}/events", {**timed(" ", 10)})))

# Private channel: invisible to non-members.
status, private_event = create("alice", secret, "Secret plan")
check("member creates in a private channel", 201, status)
check("non-member gets 404 for the event", 404, call("bob", "GET", f"/plugin/events/{private_event['id']}")[0])
check("non-member can't list", 403, call("bob", "GET", f"/plugin/channels/{secret}/events?{rng}")[0])
check("non-member can't create", 403, create("bob", secret, "Intruder")[0])

# Direct message: creator only; nobody else can see it.
status, dm = call("alice", "POST", "/channels/direct", [ids["alice"], ids["bob"]])
status, dm_event = create("alice", dm["id"], "1:1")
check("DM member creates", 201, status)
check("other DM member reads", 200, call("bob", "GET", f"/plugin/events/{dm_event['id']}")[0])
check("other DM member can't edit", 403, update("bob", dm_event, title="x")[0])
# Mattermost grants system admins read_channel everywhere, DMs included.
check("system admin outside the DM can read, as in core", 200, call("tester", "GET", f"/plugin/events/{dm_event['id']}")[0])
check("system admin outside the DM can't edit", 403, update("tester", dm_event, title="x")[0])

# Group message: no admins, so creator only even for a system admin member.
status, gm = call("alice", "POST", "/channels/group", [ids["alice"], ids["bob"], ids["tester"]])
status, gm_event = create("alice", gm["id"], "Group sync")
check("GM member creates", 201, status)
check("other GM member can't edit", 403, update("bob", gm_event, title="x")[0])
check("system admin in the GM can't edit", 403, update("tester", gm_event, title="x")[0])

# Archived channel: read-only for everyone.
status, archived_event = create("alice", oldnews, "Before archiving")
check("event created before archiving", 201, status)
check("admin archives the channel", 200, call("tester", "DELETE", f"/channels/{oldnews}")[0])
check("archived: read still works", 200, call("alice", "GET", f"/plugin/events/{archived_event['id']}")[0])
check("archived: creator can't create", 403, create("alice", oldnews, "After archiving")[0])
check("archived: creator can't edit", 403, update("alice", archived_event, title="x")[0])
check("archived: admin can't delete", 403, call("tester", "DELETE", f"/plugin/events/{archived_event['id']}")[0])

# /letsdance opens the calendar, including from a DM (under the current team).
team = call("tester", "GET", "/teams/name/dancecard")[1]["id"]
status, cmd = call("alice", "POST", "/commands/execute", {"channel_id": planning, "team_id": team, "command": "/letsdance"})
check("/letsdance links the channel calendar", f"/dancecard/dev.hialt.dancecard/calendar/{planning}", (cmd or {}).get("goto_location"))
status, cmd = call("alice", "POST", "/commands/execute", {"channel_id": dm["id"], "team_id": team, "command": "/letsdance open"})
check("/letsdance open in a DM uses the current team", f"/dancecard/dev.hialt.dancecard/calendar/{dm['id']}", (cmd or {}).get("goto_location"))

print(f"\n{name}: {sum(results)}/{len(results)} passed")
json.dump({"planning": planning, "dm": dm["id"], "gm": gm["id"], "secret": secret, "oldnews": oldnews,
           "event": event["id"]}, open(os.path.join(here, f"{name}-ids.json"), "w"))
