"""Compose and exercise exactly two independently reviewed synthetic workspaces."""
import hashlib
import http.client
import json
from pathlib import Path
import re
import selectors
import subprocess
import sys
from tempfile import TemporaryDirectory

assert len(sys.argv) in (2, 3) and Path(sys.argv[1]).is_absolute()
cli = Path(sys.argv[1]).resolve(strict=True)
secrets = (b"sample-A-omitted", b"sample-B-omitted", b"extra-terminal-omitted")
left = """loom 1;
formula number;
input amount:int64;
input private_note:string;
let n = integer.add@1.0.0(left=$inputs.amount,right=0);
output result=$steps.n;
output unrelated=$inputs.private_note;
"""
right = """loom 1;
formula title;
input label:string;
let word = text.trim@1.0.0(text=$inputs.label);
output result=$steps.word;
"""


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def run(*args, data=None, error=None):
    p = subprocess.run([cli, *args], input=data, capture_output=True, timeout=12)
    assert not any(s in p.stdout + p.stderr for s in secrets), args[0]
    if error:
        assert p.returncode == 1 and not p.stdout and json.loads(p.stderr)["code"] == error, (args[0], p.returncode, p.stderr)
    else:
        assert p.returncode == 0 and not p.stderr, (args[0], p.stderr)
        return p.stdout


with TemporaryDirectory(prefix="atomloom-pair-") as tmp:
    root = Path(tmp)

    def stage(name, source, sample):
        f = root / (name + ".loom")
        f.write_text(source, encoding="utf-8")
        pin = json.loads(run("contract-text", f))["plan_hash"]
        return f, [name, None, None, pin, "result"], sample

    def write(method, source, sample):
        f = method[1] or root / (method[0] + ".workspace")
        raw = json.dumps({"format": "atomloom.studio.workspace", "version": 1,
                          "formula": source, "inputs": sample}, ensure_ascii=False).encode()
        f.write_bytes(raw)
        method[1:3] = [f, sha(raw)]
        return method

    lf, lm, sa = stage("number", left, '{"amount":123,"private_note":"sample-A-omitted"}')
    rf, rm, sb = stage("title", right, '{"label":"sample-B-omitted"}')
    write(lm, left, sa)
    # Route B consumes independently native-compiled portable source.
    portable_b = run("compile-text", rf).decode()
    write(rm, portable_b, sb)

    def export(a=lm, b=rm, error=None):
        return run("workspace-app-pair", "reviewed", "--method", *a, "--method", *b, error=error)

    original = export()
    assert export(rm, lm) == original
    old = run("workspace-app", lm[1], "--expect-workspace", lm[2], "--expect-plan", lm[3], "--output", "result")
    native = json.loads(run("compile-text", lf))
    previous_shape = {"schema":1,"name":"workspace-app","operations":{"local.workspace_entry@1.0.0":native},
                      "routes":[{"format":"json","method":"POST","output":"result","path":"/api/run","use":"local.workspace_entry@1.0.0"}]}
    assert json.loads(old) == previous_shape
    if len(sys.argv) == 3:
        baseline = Path(sys.argv[2]).resolve(strict=True)
        assert old == subprocess.check_output([baseline,"workspace-app",lm[1],"--expect-workspace",lm[2],"--expect-plan",lm[3],"--output","result"], timeout=12)
    old_a = lm.copy()
    write(lm, left + "\n", sa)
    export(old_a, error="conflict")
    assert export() == original
    export(lm, [*rm[:3], "0"*64, rm[4]], error="conflict")
    export(lm, [*rm[:4], "unresolved"], error="invalid_input")
    absent = root / "missing"
    export(["duplicate", absent, lm[2], lm[3], "result"],
           ["duplicate", absent, rm[2], rm[3], "result"], error="conflict")
    original_b = rm.copy()
    write(rm, "loom bundle 1; entry {"+right+"}", sb)
    export(error="policy_denied")
    write(rm, portable_b, sb)
    assert rm == original_b
    assert export() == original

    app, lock = root / "app.json", root / "lock.json"
    app.write_bytes(original)
    contract = json.loads(run("app-contract", app))
    assert [(r["method"], r["path"], r["plan_hash"], r["output_schema"]["type"])
            for r in contract["routes"]] == [("POST","/api/v1/number",lm[3],"integer"),("POST","/api/v1/title",rm[3],"string")]
    lock.write_bytes(run("app-lock", app))
    assert json.loads(run("verify-app-lock", app, "--lock", lock))["status"] == "unchanged"
    fixtures = [(lm, b'{"amount":9223372036854775807,"private_note":"extra-terminal-omitted"}', b"9223372036854775807"),
                (rm, '{"label":"  Дом  "}'.encode(), '"Дом"'.encode())]
    for method, body, oracle in fixtures:
        reply = run("app-invoke", app, "POST", "/api/v1/" + method[0], "--lock", lock,
                    "--lock-sha256", sha(lock.read_bytes()), "--expect-plan", method[3], data=body)
        assert json.loads(reply) == {"result": json.loads(oracle)}
    with subprocess.Popen([cli,"serve",app,"--lock",lock,"--addr","127.0.0.1:0","--announce-address"],
                          cwd=root, stdout=subprocess.PIPE, stderr=subprocess.PIPE) as proc:
        try:
            with selectors.DefaultSelector() as sel:
                sel.register(proc.stdout, selectors.EVENT_READ)
                assert sel.select(8)
                address = json.loads(proc.stdout.readline(512))["address"]
            assert re.fullmatch(r"127\.0\.0\.1:[1-9][0-9]{0,4}", address)
            port = int(address.split(":")[1])

            def post_local(verb, path, data):
                connection = http.client.HTTPConnection("127.0.0.1", port, timeout=5)
                try:
                    connection.request(verb, path, data, {"Content-Type":"application/json"})
                    response = connection.getresponse()
                    b = response.read(4096)
                    assert not any(s in b for s in secrets)
                    return response.status, b
                finally:
                    connection.close()
            for method, body, oracle in fixtures:
                assert post_local("POST","/api/v1/"+method[0],body) == (200,oracle)
            assert post_local("POST","/api/run",b"{}")[0] == 404
            assert post_local("GET","/api/v1/number",None)[0] == 405
            assert post_local("POST","/api/v1/title",fixtures[0][1])[0] == 422
        finally:
            proc.terminate()
            try:
                stdout,stderr=proc.communicate(timeout=6)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.communicate()
                raise
        assert proc.returncode == 0 and not stdout and not stderr
print("Two reviewed workspace methods: deterministic export, separate pinned contracts, exact locked direct/HTTP JSON results.")
