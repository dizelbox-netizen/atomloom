"""Rebuild the reviewed local BEA route and check explicit stock invocations."""
from hashlib import sha256
import http.client
import json
import os
from pathlib import Path
import re
import runpy
import select
import subprocess
import sys
from tempfile import TemporaryDirectory
from time import monotonic

HERE = Path(__file__).resolve().parent
DATA = HERE.parent / "bea-release-vintages"
OP = "bea.vintages@1.0.0"
PLAN = "47e92dd036347e29631aa020a22f43fc5d5b60d0026fa4b298a26111584e926d"
LOCK_PIN = "000ac6fdad5af65d7950ee8cd9414b29f6b280d1b5f9bef51679bc7579b457dc"


def require(ok, diagnostic):
    if not ok:
        raise SystemExit(diagnostic)


def encode(value):
    return (json.dumps(value, sort_keys=True, separators=(",", ":")) + "\n").encode("utf-8")


def native(binary, cwd, *args, payload=None, code=None):
    r = subprocess.run([binary, *args], input=payload, cwd=cwd, capture_output=True,
                       timeout=15, check=False)
    if code:
        require(r.returncode == 1 and not r.stdout and json.loads(r.stderr).get("code") == code,
                "Expected native refusal without output")
        return None
    require(r.returncode == 0 and not r.stderr, "Native command failed")
    return r.stdout


def prepare(binary, scratch):
    lock = HERE / "app.lock.json"
    lock_raw = lock.read_bytes()
    require(sha256(lock_raw).hexdigest() == LOCK_PIN, "Archived lock bytes changed")
    fixture = json.loads((DATA / "input.json").read_bytes())
    formula = json.loads(native(binary, scratch, "compile-text", HERE / "vintages.loom"))
    known = [step for step in formula["steps"] if step["id"] == "known"]
    require(len(known) == 1 and known[0]["with"]["right"] == {"value": fixture["releases"]}
            and known[0]["with"]["max_age"] == {"value": fixture["max_age_seconds"]},
            "Reviewed literals differ from released archive fixture")
    manifest = {"schema": 1, "name": "bea-vintages-app", "operations": {OP: formula},
                "routes": [{"method": "POST", "path": "/vintages", "use": OP,
                            "format": "json", "output": "known"}]}
    packed = encode(manifest)
    path = scratch / "app.json"
    path.write_bytes(packed)
    require(native(binary, scratch, "app-lock", path) == lock_raw,
            "New native lock is not the independently pinned one")
    return path, lock, {"decisions": fixture["decisions"]}


def exercise(binary, scratch, manifest, lock, request):
    # Reuse the separate historical example's hand-written nine-row oracle,
    # not the output of another formula and not the current app result.
    oracle = runpy.run_path(str(DATA / "check.py"))
    gold = [{"left": {"quarter": q, "decision_unix": t}, "right": oracle["vintage"](v)}
            for q, t, v in oracle["EXPECTED"]]
    def invoke(body, *, method="POST", plan=PLAN, pin=LOCK_PIN, app=manifest, code=None):
        return native(binary, scratch, "app-invoke", app, method, "/vintages", "--lock", lock,
                      "--lock-sha256", pin, "--expect-plan", plan, payload=body, code=code)

    require(json.loads(invoke(encode(request))) == {"known": gold},
            "Locked typed invocation disagrees with nine reviewed archive decisions")
    changed = scratch / "changed.json"
    changed.write_bytes(manifest.read_bytes() + b" ")
    invoke(b"not-json", app=changed, code="conflict")
    invoke(b"not-json", pin="0" * 64, code="conflict")
    invoke(b"not-json", plan="0" * 64, code="conflict")
    invoke(b"not-json", method="GET", code="policy_denied")
    for bad in (
        encode({**request, "releases": [{"source_id": "caller-release"}]}),
        encode({**request, "max_age_seconds": 1}),
        b'{"decisions":[],"decisions":[]}',
        b'{"decisions":[{"quarter":2025,"decision_unix":1753878600}]}',
        b'{"decisions":[{"quarter":"2025-Q2","decision_unix":"1753878600"}]}',
        b'{"decisions":[{"decision_unix":1753878600}]}',
        b'{"decisions":[{"quarter":"2025-Q2","decision_unix":1753878600,"releases":[]}]}',
    ):
        invoke(bad, code="invalid_input")

    # Stock replay uses the actual HTTP handler in memory without a listener.
    replay = scratch / "replay.json"
    replay.write_bytes(encode({"schema": 1, "cases": [
        {"method": "POST", "target": "/vintages", "status": 200, "format": "json",
         "input": request, "expected": gold},
        {"method": "POST", "target": "/vintages", "status": 422, "format": "json",
         "input": {**request, "releases": []}, "expected": {"error": "invalid_input"}},
    ]}))
    require(json.loads(native(binary, scratch, "replay-app", manifest, replay, "--lock", lock))
            == {"passed": True, "cases": 2, "mismatches": []}, "HTTP route body differs")


def exercise_reviewed_openapi(binary, scratch, manifest, lock):
    source = HERE / "reviewed-input-schema.json"
    pin = "b6bc8c3c3fdc390a0636286548d2ec246583ff2003a4453e1f49278309ff54d2"
    args = ("app-openapi", manifest, "--lock", lock, "--lock-sha256", LOCK_PIN, "--operation-ids")
    plain = json.loads(native(binary, scratch, *args))
    reviewed = json.loads(native(binary, scratch, *args, "--reviewed-input-schema", source, pin))
    key = "x-atomloom-reviewed-input-schema"
    extension = reviewed["paths"]["/vintages"]["post"].pop(key)
    require(reviewed == plain, "Reviewed OpenAPI metadata changed the standard contract")
    require(extension == {"schema_version": 1, "sidecar_sha256": pin, "ports": {
        "decisions": {"type": "array", "items": {
            "type": "object", "required": ["decision_unix", "quarter"], "additionalProperties": False,
            "properties": {"quarter": {"type": "string"}, "decision_unix": {
                "type": "integer", "format": "int64", "minimum": -(1 << 63), "maximum": (1 << 63) - 1,
            }},
        }},
    }}, "Reviewed BEA record metadata differs")


def announced_port(pipe):
    deadline = monotonic() + 5
    line = bytearray()
    while len(line) < 128:
        remain = deadline - monotonic()
        require(remain > 0 and select.select([pipe], [], [], remain)[0],
                "Loopback address announcement timed out")
        byte = os.read(pipe.fileno(), 1)
        require(byte, "Server stopped before its address announcement")
        line.extend(byte)
        if byte == b"\n":
            break
    wire = re.fullmatch(rb'\{"address":"127\.0\.0\.1:([1-9][0-9]{0,4})"\}\n', line)
    require(wire and int(wire[1]) <= 65535, "Invalid numeric loopback announcement")
    return int(wire[1])


def exercise_loopback(binary, scratch, manifest, lock):
    # prepare() already regenerated and independently matched the trusted lock.
    args = [binary, "serve", manifest, "--lock", lock,
            "--addr", "127.0.0.1:0", "--announce-address"]
    with subprocess.Popen(args, cwd=scratch, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                          stderr=subprocess.DEVNULL) as child:
        try:
            port = announced_port(child.stdout)
            # Numeric address, no proxy or redirect handling.
            client = http.client.HTTPConnection("127.0.0.1", port, timeout=3)
            try:
                def post(body, status):
                    client.request("POST", "/vintages", encode(body), {"Content-Type": "application/json"})
                    with client.getresponse() as response:
                        raw = response.read(8193)
                        require(response.status == status and len(raw) <= 8192,
                                "Unexpected bounded loopback response")
                        return json.loads(raw)

                decisions = [{"quarter": "2025-Q3", "decision_unix": epoch}
                             for epoch in (1764252000, 1766496600)]
                expected = [{"left": decisions[0], "right": None}, {
                    "left": decisions[1], "right": {
                        "quarter": "2025-Q3", "source_id": "BEA25-48",
                        "quarter_end_anchor_unix": 1759276800, "publication_unix": 1766496600,
                        "gdp_annualized_tenths_percent": 43,
                    },
                }]
                require(post({"decisions": decisions}, 200) == expected, "Loopback vintage mismatch")
                require(post({"decisions": decisions, "releases": []}, 422) == {"error": "invalid_input"},
                        "Loopback caller releases were not refused")
            finally:
                client.close()
            child.terminate()
            require(child.wait(timeout=5) == 0 and not os.read(child.stdout.fileno(), 1),
                    "Server did not stop cleanly after its only announcement")
        finally:
            if child.poll() is None:
                child.kill()
                child.wait(timeout=5)


if __name__ == "__main__":
    require(len(sys.argv) == 2 or len(sys.argv) == 3 and sys.argv[2] in ("--manifest", "--loopback", "--reviewed-openapi"),
            "usage: check.py /absolute/path/to/atomloom [--manifest | --loopback | --reviewed-openapi]")
    tool = Path(sys.argv[1]).resolve(strict=True)
    with TemporaryDirectory(prefix="atomloom-bea-vintages-app-") as tmp:
        directory = Path(tmp)
        manifest, lock, request = prepare(tool, directory)
        if len(sys.argv) == 3 and sys.argv[2] == "--manifest":
            sys.stdout.buffer.write(manifest.read_bytes())
        elif len(sys.argv) == 3 and sys.argv[2] == "--loopback":
            exercise_loopback(tool, directory, manifest, lock)
            print("Locked BEA TCP: exact publication-boundary results, refusal, clean shutdown.")
        else:
            exercise(tool, directory, manifest, lock, request)
            if len(sys.argv) == 3:
                exercise_reviewed_openapi(tool, directory, manifest, lock)
                print("Reviewed OpenAPI metadata: exact nested fields; standard contract unchanged.")
            print("Locked BEA app: exact decision-only native/HTTP parity, pinned source vintages and safe refusals.")
