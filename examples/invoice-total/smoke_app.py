"""Check identical formula plans over app replay and, optionally, IPv4 loopback."""

import argparse
from copy import deepcopy
import http.client
import json
from pathlib import Path
import socket
import subprocess
import sys
import tempfile
import time

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("binary", type=Path)
parser.add_argument("--loopback", action="store_true")
args = parser.parse_args()
cli = args.binary.resolve(strict=True)
fixture = Path(__file__).resolve().parent


def run(*args):
    return subprocess.run([cli, *args], capture_output=True, check=True, timeout=16).stdout


def money(minor, currency="RUB"):
    return {"currency": currency, "minor": minor}


sample = json.loads((fixture / "input.json").read_bytes())
default = json.loads((fixture / "expected.json").read_bytes())
more = dict(sample, quantity=4)
zero = dict(sample, quantity=0, shipping=money(0))
mismatch = dict(sample, shipping=money(24900, "USD"))
exact = dict(unit_price=money(2**63 - 1), quantity=1, shipping=money(0))
overflow = dict(exact, shipping=money(1))
missing = deepcopy(sample)
del missing["quantity"]

cases = [
    ("subtotal", sample, 200, default["subtotal"]),
    ("total", sample, 200, default["total"]),
    ("total", more, 200, money(75100)),
    ("total", zero, 200, money(0)),
    ("total", exact, 200, money(2**63 - 1)),
    ("total", mismatch, 422, {"error": "invalid_input"}),
    ("total", overflow, 422, {"error": "invalid_input"}),
    ("total", missing, 422, {"error": "invalid_input"}),
]

with tempfile.TemporaryDirectory(prefix="atomloom-invoice-app-") as scratch:
    work = Path(scratch)
    app, lock, suite = (work / f for f in ("app.json", "app.lock.json", "suite.json"))
    app.write_bytes(subprocess.run(
        [sys.executable, "-I", fixture / "make_app.py", cli],
        stdin=subprocess.DEVNULL, capture_output=True, check=True, timeout=16,
    ).stdout)
    lock.write_bytes(run("app-lock", app))
    routes = json.loads(run("check-app", app))["routes"]
    assert len(routes) == 2 and routes[0]["plan"] == routes[1]["plan"]
    schemas = json.loads(run("app-contract", app, "--lock", lock))
    assert schemas["contract_version"] == 1 and schemas["name"] == "local_invoice_api"
    assert {r["path"] for r in schemas["routes"]} == {"/api/subtotal", "/api/total"}
    for r in schemas["routes"]:
        assert (r["method"], r["request_encoding"], r["response_media_type"], r["plan_hash"]) == (
            "POST", "json_body", "application/json", routes[0]["plan"])
        request = r["input_schema"]
        assert request["required"] == ["quantity", "shipping", "unit_price"]
        number = {"type":"integer", "minimum":-(1 << 63), "maximum":(1 << 63)-1}
        assert request["properties"]["quantity"] == number
        for name in ("shipping", "unit_price"):
            assert request["properties"][name] == r["output_schema"]
        assert r["output_schema"]["properties"]["minor"] == number
        assert r["output_schema"]["properties"]["currency"]["pattern"] == "^[A-Z]{3}$"
    changed = work / "changed.json"
    changed.write_bytes(app.read_bytes() + b" ")
    refused = subprocess.run([cli, "app-contract", changed, "--lock", lock],
                             capture_output=True, timeout=16)
    assert refused.returncode == 1 and not refused.stdout and json.loads(refused.stderr)["code"] == "conflict"

    suite.write_text(json.dumps({"schema": 1, "cases": [
        {"method": "POST", "target": "/api/" + port, "input": data,
         "status": status, "format": "json", "expected": result} for port,data,status,result in cases
    ]}), encoding="utf-8")
    got = json.loads(run("replay-app", app, suite, "--lock", lock))
    assert got == {"passed": True, "cases": len(cases), "mismatches": []}, got

    if args.loopback:
        with socket.socket(socket.AF_INET) as reservation:
            reservation.bind(("127.0.0.1", 0))
            port = reservation.getsockname()[1]
        process = subprocess.Popen(
            [cli, "serve", app, "--lock", lock, "--addr", f"127.0.0.1:{port}"],
            cwd=work, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
        )
        def request(route, value):
            with_connection = http.client.HTTPConnection("127.0.0.1", port, timeout=0.6)
            try:
                with_connection.request("POST", "/api/" + route, json.dumps(value),
                                        {"Content-Type": "application/json"})
                reply = with_connection.getresponse()
                return reply.status, json.loads(reply.read(65536))
            finally:
                with_connection.close()

        try:
            for _ in range(40):
                assert process.poll() is None, "server exited before readiness"
                try:
                    readiness = request("total", sample)
                except (OSError, http.client.HTTPException):
                    time.sleep(0.05)
                    continue
                assert readiness == (200, default["total"]), readiness
                break
            else:
                raise AssertionError("local server not ready")
            for route, data, status, expected in cases:
                assert request(route, data) == (status, expected), (route, status)
        finally:
            if process.poll() is None:
                process.terminate()
            try:
                process.communicate(timeout=6)
            except subprocess.TimeoutExpired:
                process.kill()
                process.communicate()
print(f"Invoice API: {len(cases)} locked {'replay and live loopback' if args.loopback else 'replay'} cases; same formula for both routes.")
