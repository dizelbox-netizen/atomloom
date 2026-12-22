"""Drive one actual HTML formula through the existing JSON protocol."""
import json
from pathlib import Path
import subprocess
import sys

cli=Path(sys.argv[1]).resolve(strict=True)
here=Path(__file__).resolve().parent
load=lambda name:json.loads((here/name).read_bytes())


def execute(request):
    p=subprocess.run([cli,"invoke"],input=json.dumps(request,ensure_ascii=False).encode()+b"\n",
                     capture_output=True,timeout=20)
    assert p.returncode==0 and not p.stderr,p.stderr
    result=json.loads(p.stdout)
    assert result["protocol"]==1 and result["request_id"]==request["request_id"]
    return result


request={"protocol":1,"request_id":"listing-html-demo","op":"run",
         "payload":{"formula":load("flow.loom.json"),"inputs":load("input.json")}}
response=execute(request)
assert response["state"]=="completed" and len(response["plan_hash"])==64
assert response["outputs"]==load("expected.json")
assert response["outputs"]["report"]["state"]["listings"][1]["price"]["minor"]==(1<<63)-1
# The trace comes from actual native execution, not static enumeration.
assert "trace" not in response
request["payload"]["trace"]="top_level"
traced=execute(request)
trace=traced.pop("trace")
assert traced==response
assert trace["scope"]=="top_level"
steps=[s["id"] for s in load("flow.loom.json")["steps"]]
assert [s["id"] for s in trace["steps"]]==steps
assert all(s["state"]=="completed" and set(s)=={"id","output_kind","state"} for s in trace["steps"])

request["request_id"]="listing-incomplete-card"
request["payload"]["inputs"]["html"]="<article class='listing'><h2>Без обязательных полей</h2></article>"
failure=execute(request)
assert failure["state"]=="failed" and failure["error"]["code"]=="invalid_input"
assert failure["error"]["node"]=="cards" and "outputs" not in failure
assert failure["trace"]=={"scope":"top_level","steps":[]}

print("JSON wire HTML workflow: completed with exact typed state and four actual step completions; malformed card failed in-band, no completed steps or partial outputs.")
