import json, urllib.request

def get(url):
    with urllib.request.urlopen(url) as r:
        return json.load(r)

d = get("http://127.0.0.1:8700/api/tasks/2026-12-18-T4041?notes_limit=30")
print("STATUS:", d.get("status"))
print("PLAN:")
for p in (d.get("plan") or []):
    print("  ", "x" if p.get("done") else " ", p.get("text"))
print("NOTES:", d.get("notes_count"))
for n in (d.get("notes") or []):
    print(f'--- [{n.get("at")}] {n.get("actor")}:')
    print((n.get("text") or "")[:1200])
