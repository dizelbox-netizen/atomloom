"""Independent synthetic route -> workspace parity for a stock CLI."""
import hashlib
import http.client
import json
from pathlib import Path
import re
import selectors
import subprocess
import sys
from tempfile import TemporaryDirectory

PATH = "/api/amount"
INNER = "local.details@1.0.0"
PUBLIC = "local.amount@1.0.0"


def verify(cli, root):
    def run(*args, data=None, code=None):
        p = subprocess.run([cli, *args], input=data, capture_output=True, timeout=10)
        if code is None:
            assert p.returncode == 0 and not p.stderr
        else:
            assert p.returncode == 1 and not p.stdout and json.loads(p.stderr)["code"] == code
        return p.stdout

    ref = lambda x: {"ref": x}
    val = lambda x: {"value": x}
    formula = lambda name, inputs, steps, outputs: dict(schema=1, name=name, inputs=inputs, steps=steps, outputs=outputs)
    step = lambda id, use, args: {"id": id, "use": use, "with": args}
    child = formula("detail", {"n": "int64"}, [
        step("exact", "integer.add@1.0.0", {"left": ref("inputs.n"), "right": val(0)}),
    ], {"value": ref("steps.exact"), "label": val("Проверенный отчёт")})
    parent = formula("amount", {"n": "int64"}, [
        step("details", INNER, {"n": ref("inputs.n")}),
        step("amount", "object.get_int64@1.0.0", {"object": ref("steps.details"), "field": val("value")}),
    ], {"result": ref("steps.amount")})
    unused = formula("unrelated", {}, [], {"hidden": val("not-a-reachable-output")})
    manifest = dict(schema=1, name="locked-reverse",
                    operations={INNER: child, PUBLIC: parent, "local.other@1.0.0": unused},
                    routes=[dict(method="POST", path=PATH, format="json", use=PUBLIC, output="result")])
    m = root / "app.json"
    m.write_text(json.dumps(manifest, ensure_ascii=False), encoding="utf-8")
    lock = root / "lock.json"
    lock.write_bytes(run("app-lock", m))
    digest = hashlib.sha256(lock.read_bytes()).hexdigest()
    plan = json.loads(lock.read_bytes())["routes"][0]["plan_sha256"]
    argv = [m, "POST", PATH, "--lock", lock, "--lock-sha256", digest, "--expect-plan", plan]
    original = m.read_bytes()
    run("app-route-workspace", *argv[:-1], "0"*64, data=b'non-JSON', code="conflict")
    wrong_lock = [*argv]
    wrong_lock[6] = "0"*64
    run("app-route-workspace", *wrong_lock, data=b'non-JSON', code="conflict")
    wrong_route = [*argv]
    wrong_route[2] = "/api/absent"
    run("app-route-workspace", *wrong_route, data=b'non-JSON', code="policy_denied")

    m.write_bytes(original+b"\n")
    run("app-route-workspace", *argv, data=b'non-JSON', code="conflict")
    m.write_bytes(original)
    run("app-route-workspace", *argv, data=b'{"n":0,"n":1}', code="invalid_input")

    with subprocess.Popen([cli, "serve", m, "--lock", lock, "--addr", "127.0.0.1:0", "--announce-address"],
                          cwd=root, stdout=subprocess.PIPE, stderr=subprocess.PIPE) as proc:
        try:
            with selectors.DefaultSelector() as sel:
                sel.register(proc.stdout, selectors.EVENT_READ)
                assert sel.select(8)
                address = json.loads(proc.stdout.readline(512))["address"]
            assert re.fullmatch(r"127\.0\.0\.1:[1-9][0-9]{0,4}", address)
            port = int(address.split(":")[1])
            f = root / "workspace.json"
            artifacts = []
            for v in (9223372036854775807, -9223372036854775808):
                payload = ('{"n":'+str(v)+'}\n').encode()
                wire = run("app-route-workspace", *argv, data=payload)
                w = json.loads(wire)
                assert set(w) == {"format", "version", "formula", "inputs"}
                assert w["format"] == "atomloom.studio.workspace" and w["version"] == 1
                assert w["inputs"].encode() == payload
                assert "Проверенный отчёт" in w["formula"] and "not-a-reachable-output" not in w["formula"]
                assert set(json.loads(w["formula"])["definitions"]) == {INNER}
                artifacts.append(w["formula"])
                f.write_bytes(wire)
                wp = hashlib.sha256(wire).hexdigest()
                assert json.loads(run("run-workspace", f, "--expect-plan", plan, "--expect-workspace", wp)) == {"result": v}
                assert json.loads(run("app-invoke", *argv, data=payload)) == {"result": v}
                conn = http.client.HTTPConnection("127.0.0.1", port, timeout=5)
                try:
                    conn.request("POST", PATH, payload, {"Content-Type": "application/json"})
                    response = conn.getresponse()
                    assert response.status == 200 and response.read(64) == str(v).encode()
                finally:
                    conn.close()
            assert artifacts[0] == artifacts[1]

        finally:
            proc.terminate()
            try:
                out, err = proc.communicate(timeout=6)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.communicate()
                raise
        assert proc.returncode == 0 and not out and not err

    # Invalid stdin would fail JSON decoding if the route were admitted.
    # Export must refuse these profiles first; the Go sentinel reader
    # separately proves it does not even read stdin.
    guarded = root / "guarded.json"
    guarded.write_text(json.dumps({
        "schema": 2, "name": "guarded",
        "operations": {PUBLIC: formula("records", {"rows": "records"}, [], {"result": ref("inputs.rows")})},
        "routes": [dict(method="POST", path=PATH, format="json", use=PUBLIC, output="result",
                        request_records={"rows": {"max_items": 2, "fields": {"n": "int64"}}})],
    }), encoding="utf-8")
    parent["outputs"]["unpublished"] = val("another-terminal-secret")
    extra = root / "extra.json"
    extra.write_text(json.dumps(manifest, ensure_ascii=False), encoding="utf-8")
    for refusal in (guarded, extra):
        bad_lock = root / "unsupported.lock.json"
        bad_lock.write_bytes(run("app-lock", refusal))
        bad_hash = hashlib.sha256(bad_lock.read_bytes()).hexdigest()
        bad_plan = json.loads(bad_lock.read_bytes())["routes"][0]["plan_sha256"]
        run("app-route-workspace", refusal, "POST", PATH, "--lock", bad_lock,
            "--lock-sha256", bad_hash, "--expect-plan", bad_plan, data=b'non-JSON', code="policy_denied")



if __name__ == "__main__":
    if len(sys.argv) != 2 or not Path(sys.argv[1]).is_absolute():
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    cli = Path(sys.argv[1]).resolve(strict=True)
    with TemporaryDirectory(prefix="atomloom-locked-reverse-") as tmp:
        verify(cli, Path(tmp))
    print("Locked route workspace: exact signed local API values, same plan and typed detached document.")
