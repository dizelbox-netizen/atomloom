"""Check the locked BEA v2 runtime schema without a listener."""
import hashlib
import http.client
import json
from pathlib import Path
import runpy
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
BASE = runpy.run_path(str(HERE / "check.py"))
native, encode, require = (BASE[k] for k in ("native", "encode", "require"))
V2_PIN = "fc98cfac8344f0ee5d22f8123cc3bee94e8a6414d51c379981a1a3549c3abc20"
MAX_ITEMS = 16
RULE = {"max_items": MAX_ITEMS, "fields": {"quarter": "string", "decision_unix": "int64"}}


def prepare(tool, work):
    v1, v1_lock, request = BASE["prepare"](tool, work)
    manifest = json.loads(v1.read_bytes())
    manifest["schema"] = 2
    manifest["routes"][0]["request_records"] = {"decisions": RULE}
    v2 = work / "app-v2.json"
    v2.write_bytes(encode(manifest))
    lock = HERE / "app-v2.lock.json"
    lock_raw = lock.read_bytes()
    require(hashlib.sha256(lock_raw).hexdigest() == V2_PIN
            and native(tool, work, "app-lock", v2) == lock_raw, "Reviewed v2 lock differs")

    return v1, v1_lock, request, manifest, v2, lock


def check(tool, work, prepared):
    v1, v1_lock, request, manifest, v2, lock = prepared

    def invoke(body, code=None, source=v2, use_lock=lock, pin=V2_PIN):
        return native(tool, work, "app-invoke", source, "POST", "/vintages",
                      "--lock", use_lock, "--lock-sha256", pin, "--expect-plan", BASE["PLAN"],
                      payload=body, code=code)

    def schema(source, route_lock, pin):
        export = native(tool, work, "app-openapi", source, "--lock", route_lock, "--lock-sha256", pin)
        return json.loads(export)["paths"]["/vintages"]["post"]["requestBody"]["content"]["application/json"]["schema"]["properties"]["decisions"]

    require(schema(v1, v1_lock, BASE["LOCK_PIN"]) == {
        "type": "array", "items": {"type": "object"}}, "v1 OpenAPI changed")
    require(schema(v2, lock, V2_PIN) == {"type": "array", "maxItems": MAX_ITEMS, "items": {
        "type": "object", "additionalProperties": False, "required": ["decision_unix", "quarter"],
        "properties": {"quarter": {"type": "string"}, "decision_unix": {
            "type": "integer", "format": "int64", "minimum": -(1 << 63), "maximum": (1 << 63) - 1,
        }},
    }}, "v2 standard OpenAPI differs from the guarded record contract")

    independent = runpy.run_path(str(BASE["DATA"] / "check.py"))
    gold = [{"left": {"quarter": q, "decision_unix": t}, "right": independent["vintage"](v)}
            for q, t, v in independent["EXPECTED"]]
    require(json.loads(invoke(encode(request))) == {"known": gold}, "Unexpected historical results")
    schema_drift = work / "app-drift.json"
    manifest["routes"][0]["request_records"]["decisions"]["max_items"] = MAX_ITEMS + 1
    schema_drift.write_bytes(encode(manifest))
    invoke(b"invalid before parse", "conflict", use_lock=v1_lock, pin=BASE["LOCK_PIN"])
    invoke(b"invalid before parse", "conflict", source=schema_drift)

    at_cap = {"decisions": [request["decisions"][0]] * MAX_ITEMS}
    over_cap = {"decisions": [request["decisions"][0]] * (MAX_ITEMS + 1)}
    require(json.loads(invoke(encode(at_cap))) == {"known": [gold[0]] * MAX_ITEMS},
            "Valid v2 boundary was rejected")
    require(json.loads(invoke(encode(over_cap), source=v1, use_lock=v1_lock, pin=BASE["LOCK_PIN"]))
            == {"known": [gold[0]] * (MAX_ITEMS + 1)}, "v1 unexpectedly enforced the v2 cap")

    bad = [
        ({"decisions": [{"decision_unix": 0}]}, "invalid_input", 422),
        ({"decisions": [{"quarter": None, "decision_unix": 0}]}, "invalid_input", 422),
        ({"decisions": [{"quarter": "2025-Q3", "decision_unix": "0"}]}, "invalid_input", 422),
        ({"decisions": [{"quarter": "2025-Q3", "decision_unix": 0, "releases": []}]}, "invalid_input", 422),
        ({"decisions": [], "releases": []}, "invalid_input", 422),
        (over_cap, "limit", 422),
    ]
    for body, code, _ in bad:
        invoke(encode(body), code)
    replay = work / "replay-v2.json"
    replay.write_bytes(encode({"schema": 1, "cases": [{
        "method": "POST", "target": "/vintages", "status": status, "format": "json",
        "input": body, "expected": expected,
    } for body, status, expected in [(request, 200, gold), (at_cap, 200, [gold[0]] * MAX_ITEMS)] + [
        (body, status, {"error": code}) for body, code, status in bad
    ]]}))
    require(json.loads(native(tool, work, "replay-app", v2, replay, "--lock", lock))
            == {"passed": True, "cases": len(bad) + 2, "mismatches": []}, "v2 HTTP ingress differs")


def loopback(tool, work, prepared):
    _, _, _, _, v2, lock = prepared
    args = [tool, "serve", v2, "--lock", lock, "--addr", "127.0.0.1:0", "--announce-address"]
    with subprocess.Popen(args, cwd=work, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                          stderr=subprocess.DEVNULL) as child:
        try:
            port = BASE["announced_port"](child.stdout)
            client = http.client.HTTPConnection("127.0.0.1", port, timeout=3)
            try:
                def post(body, status):
                    client.request("POST", "/vintages", encode(body), {"Content-Type": "application/json"})
                    with client.getresponse() as response:
                        raw = response.read(8193)
                        require(response.status == status and len(raw) <= 8192,
                                "Unexpected bounded v2 loopback response")
                        return json.loads(raw)

                rows = [{"quarter": "2025-Q3", "decision_unix": epoch}
                        for epoch in (1766496599, 1766496600)]
                vintage = runpy.run_path(str(BASE["DATA"] / "check.py"))["vintage"]
                require(post({"decisions": rows}, 200) == [
                    {"left": rows[0], "right": None},
                    {"left": rows[1], "right": vintage("BEA25-48")},
                ], "v2 historical publication boundary differs")
                require(post({"decisions": [{**rows[1], "extra": None}]}, 422)
                        == {"error": "invalid_input"}, "v2 loopback nested field closure differs")
                require(post({"decisions": [rows[1]] * (MAX_ITEMS + 1)}, 422)
                        == {"error": "limit"}, "v2 loopback maximum row count differs")
            finally:
                client.close()
            child.terminate()
            require(child.wait(timeout=5) == 0 and not child.stdout.read(1),
                    "v2 server did not stop cleanly after its only announcement")
        finally:
            if child.poll() is None:
                child.kill()
                child.wait(timeout=5)


if __name__ == "__main__":
    require(len(sys.argv) == 2 or len(sys.argv) == 3 and sys.argv[2] in ("--manifest", "--loopback"),
            "usage: check-v2.py /absolute/path/to/atomloom [--manifest | --loopback]")
    binary = Path(sys.argv[1]).resolve(strict=True)
    with TemporaryDirectory(prefix="atomloom-bea-v2-") as directory:
        work = Path(directory)
        prepared = prepare(binary, work)
        if len(sys.argv) == 2:
            check(binary, work, prepared)
            print("BEA v2: standard nested OpenAPI, exact historical results, guarded native and HTTP ingress.")
        elif sys.argv[2] == "--manifest":
            sys.stdout.buffer.write(prepared[4].read_bytes())
        else:
            loopback(binary, work, prepared)
            print("BEA v2 stock TCP: exact publication boundary, closed rows, enforced cap, clean shutdown.")
