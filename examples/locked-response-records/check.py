"""Verify closed response rows through stock direct and loopback interfaces."""
import hashlib
import http.client
import json
from pathlib import Path
import re
import selectors
import socket
import subprocess
import sys
from tempfile import TemporaryDirectory

if len(sys.argv) != 2 or not Path(sys.argv[1]).is_absolute():
    raise SystemExit("usage: check.py /absolute/path/to/atomloom")
CLI = Path(sys.argv[1]).resolve(strict=True)
SENTINEL = b"synthetic-unexpected-output"
ROWS = b'[{"good":true,"n":-9223372036854775808,"tag":"min"},{"good":false,"n":9223372036854775807,"tag":"max"}]'
REQUEST = b'{"rows":' + ROWS + b'}'
CLOSED = {
    "type": "array", "maxItems": 3,
    "items": {"type": "object", "additionalProperties": False,
              "required": ["good", "n", "tag"], "properties": {
                  "good": {"type": "boolean"},
                  "n": {"type": "integer", "format": "int64",
                        "minimum": -2**63, "maximum": 2**63 - 1},
                  "tag": {"type": "string"},
              }},
}


def check(root):
    def run(*args, data=None, denied=None):
        p = subprocess.run([CLI, *args], cwd=root, input=data,
                           stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=8)
        if denied is not None:
            assert p.returncode != 0 and not p.stdout and denied in p.stderr and SENTINEL not in p.stderr
        else:
            assert p.returncode == 0 and not p.stderr, (args[0], p.stderr)
        return p.stdout

    def send(port, path):
        conn = http.client.HTTPConnection("127.0.0.1", port, timeout=4)
        try:
            conn.request("POST", path, REQUEST, {"Content-Type": "application/json"})
            response = conn.getresponse()
            return response.status, response.read(4096)
        finally:
            conn.close()

    source = {"schema": 1, "name": "echo", "inputs": {"rows": "records"}, "steps": [],
              "outputs": {"result": {"ref": "inputs.rows"}}}
    extra = {**source, "name": "add-extra",
             "steps": [{"id": "expanded", "use": "records.concat@1.0.0", "with": {
                 "rows": {"ref": "inputs.rows"},
                 "more": {"value": [{"n": 3, "good": False, "tag": "unselected",
                                     "unexpected": SENTINEL.decode("ascii")}]}}}],
             "outputs": {"result": {"ref": "steps.expanded"}}}
    operations = {"fixture.echo@1.0.0": source, "fixture.extra@1.0.0": extra}
    routes = [{"method": "POST", "path": "/rows", "use": "fixture.echo@1.0.0",
               "format": "json", "output": "result"},
              {"method": "POST", "path": "/unexpected", "use": "fixture.extra@1.0.0",
               "format": "json", "output": "result"}]
    guarded = [dict(r, response_records={"max_items": 3,
                                        "fields": {"n": "int64", "tag": "string", "good": "bool"}})
               for r in routes]
    manifest = root / "guarded.json"
    legacy = root / "legacy.json"
    lock = root / "app.lock.json"
    for path, schema, roster in [(manifest, 3, guarded), (legacy, 1, routes)]:
        path.write_text(json.dumps({"schema": schema, "name": "rows", "operations": operations,
                                    "routes": roster}), encoding="utf-8")

    lock.write_bytes(run("app-lock", manifest))
    current = json.loads(lock.read_bytes())
    old = json.loads(run("app-lock", legacy))
    by_path = {r["path"]: r["plan_sha256"] for r in current["routes"]}
    assert by_path == {r["path"]: r["plan_sha256"] for r in old["routes"]}
    assert current["manifest_sha256"] != old["manifest_sha256"]
    lock_sha = hashlib.sha256(lock.read_bytes()).hexdigest()
    flags = ["--lock", lock, "--lock-sha256", lock_sha]
    assert json.loads(run("app-contract", manifest))["contract_version"] == 1
    openapi = json.loads(run("app-openapi", manifest, *flags))
    for path in by_path:
        assert openapi["paths"][path]["post"]["responses"]["200"]["content"]["application/json"]["schema"] == CLOSED
    def route_args(path, pin=None):
        return [manifest, "POST", path, *flags, "--expect-plan", pin or by_path[path]]

    direct = json.loads(run("app-invoke", *route_args("/rows"), data=REQUEST))["result"]
    assert direct == json.loads(ROWS)
    assert json.loads(run("app-check-request", *route_args("/unexpected"), data=REQUEST))["status"] == "admitted"
    run("app-invoke", *route_args("/unexpected"), data=REQUEST, denied=b"failed")
    run("app-invoke", *route_args("/rows", "0" * 64), data=b"invalid input", denied=b"conflict")
    run("app-route-workspace", *route_args("/rows"), data=b"invalid input", denied=b"denied")

    with subprocess.Popen([CLI, "serve", manifest, "--lock", lock, "--addr",
                           "127.0.0.1:0", "--announce-address"],
                          cwd=root, stdout=subprocess.PIPE, stderr=subprocess.PIPE) as proc:
        try:
            with selectors.DefaultSelector() as selector:
                selector.register(proc.stdout, selectors.EVENT_READ)
                assert selector.select(8), "owned listener did not announce"
                address = json.loads(proc.stdout.readline(512))["address"]
            assert re.fullmatch(r"127\.0\.0\.1:[1-9][0-9]{0,4}", address)
            port = int(address.split(":")[1])
            assert send(port, "/rows") == (200, ROWS)
            assert send(port, "/unexpected") == (500, b'{"error":"failed"}\n')
        finally:
            proc.terminate()
            try:
                stdout, stderr = proc.communicate(timeout=6)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.communicate()
                raise
        assert proc.returncode == 0 and not stdout and not stderr
    try:
        conn = socket.create_connection(("127.0.0.1", port), timeout=1)
    except ConnectionRefusedError:
        pass
    else:
        conn.close()
        raise AssertionError("owned listener still accepting connections")


with TemporaryDirectory(prefix="atomloom-locked-response-records-") as scratch:
    check(Path(scratch))
print("Locked response records: exact OpenAPI, direct and loopback Min/MaxInt64, redacted HTTP 500, listener stopped.")
