"""Check the workspace-generated local AppHost route using a stock CLI."""
import hashlib
import http.client
import json
from pathlib import Path
import re
import selectors
import subprocess
import sys
from tempfile import TemporaryDirectory

if len(sys.argv) != 2 or not Path(sys.argv[1]).is_absolute():
    raise SystemExit("usage: check.py /absolute/path/to/atomloom")
cli = Path(sys.argv[1]).resolve(strict=True)
if not cli.is_file():
    raise SystemExit("AtomLoom CLI must be a file")
SOURCE = """loom 1;
formula checked_route;
input count:int64;
input unrelated:string;
let rounded = integer.add@1.0.0(left=$inputs.count,right=0);
output amount=$steps.rounded;
output extra=$inputs.unrelated;
"""
EXAMPLE_SENTINEL = b"do-not-copy-this-local-workspace-sample"
REQUEST_SENTINEL = "do-not-return-this-unselected-output"


def run(*argv, data=None, refused=False):
    result = subprocess.run([cli, *argv], input=data, capture_output=True, timeout=10)
    if refused:
        assert result.returncode == 1 and not result.stdout and EXAMPLE_SENTINEL not in result.stderr
    else:
        assert result.returncode == 0 and not result.stderr, (argv[0], result.stderr)
    return result.stdout


def send(port, body, headers=None, path="/api/run"):
    c = http.client.HTTPConnection("127.0.0.1", port, timeout=5)
    try:
        c.request("POST", path, body, {"Content-Type":"application/json", **(headers or {})})
        r = c.getresponse()
        b = r.read(4096)
        assert REQUEST_SENTINEL.encode() not in b and EXAMPLE_SENTINEL not in b
        return r.status, b
    finally:
        c.close()


with TemporaryDirectory(prefix="workspace-app-acceptance-") as tmp:
    root = Path(tmp)
    source = root / "formula.loom"
    source.write_text(SOURCE)
    portable = root / "formula.json"
    portable.write_bytes(run("compile-text", source))
    plan = json.loads(run("explain", portable))["hash"]
    ws = root / "workspace.json"

    def write_workspace(formula, sample):
        ws.write_bytes(json.dumps({"version":1,"format":"atomloom.studio.workspace",
                                   "formula":formula,"inputs":sample}, ensure_ascii=False).encode())
        return hashlib.sha256(ws.read_bytes()).hexdigest()

    pin = write_workspace(SOURCE, '{"count":-9223372036854775808,"unrelated":"' + EXAMPLE_SENTINEL.decode() + '"}')

    def export(wpin, ppin=plan, output="amount", refused=False):
        return run("workspace-app", ws, "--expect-workspace", wpin, "--expect-plan",
                   ppin, "--output", output, refused=refused)

    manifest = root / "app.json"
    reviewed = export(pin)
    assert export(pin) == reviewed
    assert EXAMPLE_SENTINEL not in reviewed and b"-9223372036854775808" not in reviewed
    assert json.loads(reviewed)["routes"] == [
        {"format":"json","method":"POST","output":"amount","path":"/api/run","use":"local.workspace_entry@1.0.0"}
    ]
    export(pin, "0"*64, refused=True)
    export(pin, output="no_such_output", refused=True)
    pp = write_workspace(portable.read_text(), "other workspace sample")
    assert export(pp) == reviewed
    export(pin, refused=True)
    bundle = write_workspace("loom bundle 1; entry {"+SOURCE+"}", "")
    export(bundle, refused=True)
    malformed = write_workspace(SOURCE.replace("integer.add@1.0.0","invalid.missing@1.0.0"), "")
    export(malformed, refused=True)

    manifest.write_bytes(reviewed)
    lock = root / "lock.json"
    checked = json.loads(run("check-app", manifest))
    assert checked["routes"][0]["plan"] == plan
    lock.write_bytes(run("app-lock", manifest))
    lock_pin = hashlib.sha256(lock.read_bytes()).hexdigest()
    assert json.loads(run("verify-app-lock", manifest, "--lock", lock))["status"] == "unchanged"
    payload = json.dumps({"count":9223372036854775807,"unrelated":REQUEST_SENTINEL}).encode()
    named = run("app-invoke", manifest, "POST", "/api/run", "--lock", lock,
                "--lock-sha256", lock_pin, "--expect-plan", plan, data=payload)
    assert json.loads(named) == {"amount":9223372036854775807}

    with subprocess.Popen([cli,"serve",manifest,"--lock",lock,"--addr","127.0.0.1:0","--announce-address"],
                          cwd=root, stdout=subprocess.PIPE, stderr=subprocess.PIPE) as proc:
        try:
            with selectors.DefaultSelector() as sel:
                sel.register(proc.stdout,selectors.EVENT_READ)
                assert sel.select(8)
                address = json.loads(proc.stdout.readline(512))["address"]
            assert re.fullmatch(r"127\.0\.0\.1:[1-9][0-9]{0,4}",address)
            port = int(address.split(":")[1])
            assert send(port,payload) == (200,b"9223372036854775807")
            assert send(port,payload,{"Host":"not-local.invalid"})[0] == 403
            assert send(port,payload,path="/not-a-route")[0] == 404
            assert send(port,b'{"count":"invalid","unrelated":"'+REQUEST_SENTINEL.encode()+b'"}')[0] == 422
        finally:
            proc.terminate()
            try:
                stdout, stderr = proc.communicate(timeout=6)
            except subprocess.TimeoutExpired:
                proc.kill(); proc.communicate(); raise
        assert proc.returncode == 0 and not stdout and not stderr
print("Workspace app: deterministic flat text/portable manifest, exact lock/invoke/loopback parity without workspace sample or unselected response.")
