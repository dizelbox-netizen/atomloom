"""Use the stock CLI to distinguish JSON admission from formula execution."""
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

ROUTE = "/api/totals"
PRIVATE = "synthetic-private-request-tag"
OP = "local.report@1.0.0"


def manifest():
    # Deliberately generate this fixture independently. Its route guard is
    # stricter than the plan's generic records input, which only uses n.
    formula = {
        "schema": 1, "name": "totals", "inputs": {"entries": "records"},
        "steps": [{"id": "sum", "use": "records.sum@1.0.0",
                   "with": {"rows": {"ref": "inputs.entries"}, "key": {"value": "n"}}}],
        "outputs": {"total": {"ref": "steps.sum"}},
    }
    route = {"method": "POST", "path": ROUTE, "use": OP, "format": "json",
             "output": "total", "request_records": {
                 "entries": {"max_items": 2, "fields": {"n": "int64", "tag": "string"}}}}
    return {"schema": 2, "name": "bounded-totals", "operations": {OP: formula}, "routes": [route]}


def run_cli(cli, *args, payload=None, code=None):
    result = subprocess.run([cli, *args], input=payload, capture_output=True, timeout=8)
    if code is None:
        if result.returncode != 0 or result.stderr:
            raise SystemExit(f"Unexpected stock result for {args[0]}")
    elif result.returncode != 1 or result.stdout or json.loads(result.stderr).get("code") != code:
        raise SystemExit(f"Expected closed {code} refusal for {args[0]}")
    if PRIVATE.encode() in result.stdout or PRIVATE.encode() in result.stderr:
        raise SystemExit("CLI reported private fixture data")
    return result.stdout


def encode(entries):
    return json.dumps({"entries": entries}).encode()


def verify(cli, directory):
    app, lock = directory / "app.json", directory / "app.lock.json"
    app.write_text(json.dumps(manifest(), ensure_ascii=False), encoding="utf-8")
    lock_bytes = run_cli(cli, "app-lock", app)
    lock.write_bytes(lock_bytes)
    routes = json.loads(lock_bytes)["routes"]
    if len(routes) != 1 or routes[0]["path"] != ROUTE:
        raise SystemExit("Wrong locked route")
    plan = routes[0]["plan_sha256"]
    pin = sha256(lock_bytes).hexdigest()
    prefix = [app, "POST", ROUTE, "--lock", lock, "--lock-sha256", pin, "--expect-plan"]
    args = [*prefix, plan]
    exact = {"status":"admitted","method":"POST","path":ROUTE,"plan_sha256":plan}
    for bound, step in ((9223372036854775807, 1), (-9223372036854775808, -1)):
        first = {"n": bound, "tag": PRIVATE}
        overflow = encode([first, {"n": step, "tag": "more"}])
        if json.loads(run_cli(cli, "app-check-request", *args, payload=overflow)) != exact:
            raise SystemExit("Unexpected receipt shape")
        # The exact same structurally admitted body is not executable.
        run_cli(cli, "app-invoke", *args, payload=overflow, code="invalid_input")
        # This parallel control proves exact int64 transport of the boundary.
        if json.loads(run_cli(cli, "app-invoke", *args, payload=encode([first]))) != {"total": bound}:
            raise SystemExit("Stock boundary control is not exact")
    req_invalid = (
        encode([{"n": 0}]),  # the formula can sum it, but the route requires tag
        encode([{"n": "0", "tag": PRIVATE}]),
        encode([{"n": 0, "tag": PRIVATE, "unexpected": False}]),
        b'{"entries":[],"entries":[]}',
    )
    for payload in req_invalid:
        run_cli(cli, "app-check-request", *args, payload=payload, code="invalid_input")
    run_cli(cli, "app-check-request", *args,
            payload=encode([{"n": 1, "tag": PRIVATE}] * 3), code="limit")
    run_cli(cli, "app-check-request", *prefix, "0"*64,
            payload=b"not valid JSON", code="conflict")


if __name__ == "__main__":
    if len(sys.argv) != 2 or not Path(sys.argv[1]).is_absolute():
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    cli = Path(sys.argv[1]).resolve(strict=True)
    if not cli.is_file():
        raise SystemExit("AtomLoom CLI must be a file")
    with TemporaryDirectory(prefix="atomloom-locked-request-") as scratch:
        verify(cli, Path(scratch))
    print("Locked request admission: exact signed boundaries checked, guarded schema enforced, runtime rejection remains separate.")
