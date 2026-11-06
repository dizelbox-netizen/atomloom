import json, time, urllib.request
url = "http://127.0.0.1:8700/api/tasks/2026-11-04-T403"
seen = []
for i in range(120):
    try:
        t = json.load(urllib.request.urlopen(url))
    except Exception as e:
        print("err", e); time.sleep(15); continue
    st = t.get("status")
    if st != "open" and st != "in_progress":
        print("STAGE_STATUS", st, "|", (t.get("result") or "")[:200])
        raise SystemExit(0)
    if st == "in_progress" and seen[-1:] != ["ip"]:
        seen.append("ip"); print("taken by agent, working...")
    time.sleep(15)
print("timeout after 30 min")
