"""Regenerate the closed local API and verify it without starting a server."""
import hashlib
import json
from pathlib import Path
import runpy
import subprocess
import sys
import tempfile

def encode(obj):
    return json.dumps(obj,ensure_ascii=False,separators=(",",":"),sort_keys=True).encode()+b"\n"

def digest(raw):
    return hashlib.sha256(raw).hexdigest()

def check(binary, examples, saved, staging):
    base = examples / "ordered-quantity-csv"
    def cli(*args, body=None, denied=None):
        p = subprocess.run([binary,*args],cwd=staging,input=body,capture_output=True,timeout=12,
                           stdin=subprocess.DEVNULL if body is None else None)
        if denied:
            assert p.returncode==1 and not p.stdout and json.loads(p.stderr)["code"]==denied, args[0]
        else:
            assert p.returncode==0 and not p.stderr, (args[0],p.stderr)
        return p.stdout

    source=(base/"flow.loom").read_text()
    prefix=source[:source.index("output matches=")]
    names=("matches","supply_remaining","requests_remaining")
    for i,name in enumerate(names):
        prior="{}" if i==0 else f"$steps.report_{i}"
        prefix+=f'let report_{i+1} = object.set_records@1.0.0(object={prior},field="{name}",value=$steps.{name});\n'
    raw=(prefix+"output report=$steps.report_3;\n").encode()
    flow, ws, app, lock=(staging/name for name in ("flow.loom","workspace.json","app.json","app.lock.json"))
    flow.write_bytes(raw)
    ws.write_bytes(encode(dict(format="atomloom.studio.workspace",version=1,formula=raw.decode(),inputs="{}")))
    plan=json.loads(cli("contract-text",flow))["plan_hash"]
    exported=json.loads(cli("workspace-app",ws,"--expect-workspace",digest(ws.read_bytes()),
                            "--expect-plan",plan,"--output","report"))
    exported["schema"]=4
    route,=exported["routes"]
    assert (route["method"],route["path"],route["output"])==("POST","/api/run","report")
    common={"id":"string","key":"string","quantity":"int64"}
    route["response_object"]={"fields":{
        "matches":{"kind":"records","max_items":255,
                   "fields":{"key":"string","supply_id":"string","demand_id":"string","quantity":"int64"}},
        "supply_remaining":{"kind":"records","max_items":128,"fields":common},
        "requests_remaining":{"kind":"records","max_items":128,"fields":common},
    }}
    app.write_bytes(encode(exported))
    lock.write_bytes(cli("app-lock",app))
    assert cli("verify-app-lock",app,"--lock",lock)
    pin=digest(lock.read_bytes())
    contract=cli("app-contract",app,"--lock",lock)
    openapi=cli("app-openapi",app,"--lock",lock,"--lock-sha256",pin)
    wire,=json.loads(contract)["routes"]
    assert wire["plan_hash"]==plan
    ins=wire["input_schema"]
    assert ins["additionalProperties"] is False
    assert ins["required"]==["requests_csv","supply_csv"]
    assert ins["properties"]=={k:{"type":"string"} for k in ins["required"]}
    out=wire["output_schema"]
    assert out["additionalProperties"] is False and set(out["required"])==set(names)
    for name,rules in route["response_object"]["fields"].items():
        prop=out["properties"][name]
        item=prop["items"]
        assert prop["maxItems"]==rules["max_items"] and item["additionalProperties"] is False
        assert set(item["required"])==set(rules["fields"])
        for field,kind in rules["fields"].items():
            expected=({"type":"integer","minimum":-9223372036854775808,"maximum":9223372036854775807}
                      if kind=="int64" else {"type":"string"})
            assert item["properties"][field]==expected
    artifacts={"flow.loom":raw,"app.json":app.read_bytes(),"app.lock.json":lock.read_bytes(),
               "contract.json":contract,"openapi.json":openapi}
    fixture=json.loads((base/"input.json").read_bytes())
    oracle=runpy.run_path(str(base/"oracle.py"))["oracle"]
    expected=oracle(fixture)
    assert expected==json.loads((base/"expected.json").read_bytes())
    args=(app,"POST","/api/run","--lock",lock,"--lock-sha256",pin,"--expect-plan",plan)
    def admitted(data):
        assert json.loads(cli("app-check-request",*args,body=encode(data)))=={
            "method":"POST","path":"/api/run","plan_sha256":plan,"status":"admitted"}
    admitted(fixture)
    assert json.loads(cli("app-invoke",*args,body=encode(fixture)))=={"report":expected}
    for data in ({"supply_csv":fixture["supply_csv"]},dict(fixture,extra="synthetic"),dict(fixture,supply_csv=[])):
        for verb in ("app-check-request","app-invoke"):
            cli(verb,*args,body=encode(data),denied="invalid_input")
    malformed=dict(fixture,requests_csv="id,quantity,key\n")
    admitted(malformed)
    cli("app-invoke",*args,body=encode(malformed),denied="invalid_input")
    for verb in ("app-check-request","app-invoke"):
        cli(verb,*args[:-1],"0"*64,body=encode(fixture),denied="conflict")
    route["response_object"]["fields"]["matches"]["max_items"]=254
    changed=staging/"changed.json";changed.write_bytes(encode(exported))
    cli("app-openapi",changed,"--lock",lock,"--lock-sha256",pin,denied="conflict")
    for name, data in artifacts.items():
        assert (saved / name).read_bytes() == data, name
    print("Exact locked allocation: independent synthetic oracle, shape/domain separation and stale refusals.")


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: check.py TRUSTED_ATOMLOOM")
    here = Path(__file__).resolve().parent
    with tempfile.TemporaryDirectory(prefix="ordered-quantity-api-") as tmp:
        check(Path(sys.argv[1]).resolve(strict=True), here.parent, here, Path(tmp))
