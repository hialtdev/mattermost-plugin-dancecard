"""W8.1 / R-PURGE-1–3 on a disposable e2e/start.sh server.

Creates events in `planning` (to be permanently deleted), `oldnews` (to be
archived) and `secret` (left alone), then restarts the plugin so the daily
cleanup job runs now, twice: once to mark the deleted channel, and once more
after the mark is backdated past the 24-hour wait.

Usage: python3 -I e2e/purge_check.py <name> <port>
"""
import datetime as dt
import json
import os
import subprocess
import sys
import time
import urllib.request

name, port = sys.argv[1], sys.argv[2]
base = f"http://127.0.0.1:{port}"
here = os.path.dirname(os.path.abspath(__file__))
creds = dict(line.split() for line in open(os.path.join(here, f"{name}-users.txt")) if line.strip())
PLUGIN = "dev.hialt.dancecard"


def mm(*args):
    return subprocess.run(["docker", "exec", f"{name}-mm", "mmctl", "--local", *args], capture_output=True, text=True, check=True).stdout


def sql(q):
    return subprocess.run(["docker", "exec", f"{name}-db", "psql", "-U", "mmuser", "-d", "mattermost", "-At", "-c", q], capture_output=True, text=True, check=True).stdout.strip()


def api(method, path, body=None, token=None):
    data = None if body is None else json.dumps(body).encode()
    r = urllib.request.Request(base + path, data=data, method=method, headers={"Content-Type": "application/json", "X-Requested-With": "XMLHttpRequest"})
    if token:
        r.add_header("Authorization", f"Bearer {token}")
    with urllib.request.urlopen(r) as resp:
        raw = resp.read()
        return resp.headers, json.loads(raw) if raw else None


def restart_plugin_and_run_job():
    sql(f"DELETE FROM pluginkeyvaluestore WHERE pluginid='{PLUGIN}' AND pkey='cron_channel_purge'")
    mm("plugin", "disable", PLUGIN)
    mm("plugin", "enable", PLUGIN)
    for _ in range(30):
        if sql(f"SELECT count(*) FROM pluginkeyvaluestore WHERE pluginid='{PLUGIN}' AND pkey='cron_channel_purge'") == "1":
            time.sleep(2)
            return
        time.sleep(1)
    raise SystemExit("cleanup job did not run")


def counts(channel_id):
    return sql(f"SELECT (SELECT count(*) FROM dancecard_channels WHERE id='{channel_id}'), (SELECT count(*) FROM dancecard_events WHERE channel_id='{channel_id}')")


hdrs, _ = api("POST", "/api/v4/users/login", {"login_id": "tester", "password": creds["tester"]})
tok = hdrs["Token"]
team = api("GET", "/api/v4/teams/name/dancecard", token=tok)[1]
chans = {n: api("GET", f"/api/v4/teams/{team['id']}/channels/name/{n}", token=tok)[1]["id"] for n in ("planning", "oldnews", "secret")}
for n, cid in chans.items():
    api("POST", f"/plugins/{PLUGIN}/api/v1/channels/{cid}/events", {"title": f"W8.1 {n}", "all_day": True, "start_date": "2026-12-10", "end_date": "2026-12-11", "time_zone": "UTC"}, tok)

mm("channel", "archive", "dancecard:oldnews")
mm("channel", "delete", "dancecard:planning", "--confirm")
mark = f"purge_missing_{chans['planning']}"
results = {}

restart_plugin_and_run_job()
marked = sql(f"SELECT convert_from(pvalue,'UTF8') FROM pluginkeyvaluestore WHERE pluginid='{PLUGIN}' AND pkey='{mark}'")
results["deleted channel marked, not purged"] = bool(marked) and counts(chans["planning"]) == "1|1"
results["archived channel not marked"] = sql(f"SELECT count(*) FROM pluginkeyvaluestore WHERE pluginid='{PLUGIN}' AND pkey='purge_missing_{chans['oldnews']}'") == "0"

old = (dt.datetime.now(dt.timezone.utc) - dt.timedelta(hours=25)).strftime("%Y-%m-%dT%H:%M:%SZ")
sql(f"UPDATE pluginkeyvaluestore SET pvalue=convert_to('{old}','UTF8') WHERE pluginid='{PLUGIN}' AND pkey='{mark}'")
restart_plugin_and_run_job()
results["deleted channel purged after 24 h"] = counts(chans["planning"]) == "0|0"
results["mark removed"] = sql(f"SELECT count(*) FROM pluginkeyvaluestore WHERE pluginid='{PLUGIN}' AND pkey='{mark}'") == "0"
results["archived channel keeps its calendar"] = counts(chans["oldnews"]) == "1|1"
results["other channel untouched"] = counts(chans["secret"]) == "1|1"
for k, v in results.items():
    print(f"{'PASS' if v else 'FAIL'} {name}: {k}")
sys.exit(0 if all(results.values()) else 1)
