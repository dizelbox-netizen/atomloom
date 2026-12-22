"""Verify one stock locked local API handoff for the three-CSV formula."""
import hashlib
import http.client
import re
import selectors
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

PATH = "/api/run"
OP = "local.workspace_entry@1.0.0"
PINS = (
    "8f20b66b33d19bfdefdd0a2eb84f3c3ff09781247b3790008cb0b5a083488881",  # Workspace
    "4a69388c1f26e658151a37fb9e1a2f340f6df8b64c84c98122ccf9a9b126c99a",  # Native plan
    "a55b861a340460dd8174f17204ed9f20fb76fce8d2bb9ed7f4088d6aa3df0ec9",  # Manifest
    "6fa6429843829affd3da04d3c3bad9b0d2a08118ba574a686664113c7d3a2d33",  # Lock
    "1a806da5cf25c82d4a7394336baca7194b3d1bfc57550caa4af705edf2db9ca6",  # Contract
)


def encode(value):
    return json.dumps(value, ensure_ascii=False, separators=(",", ":")).encode("utf-8")


def digest(raw):
    return hashlib.sha256(raw).hexdigest()


def loopback(binary, root, manifest, lock, fixture, conflict, expected, expected_conflict):
    with subprocess.Popen(
        [binary, "serve", manifest, "--lock", lock, "--addr", "127.0.0.1:0", "--announce-address"],
        cwd=root, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
    ) as server:
        try:
            with selectors.DefaultSelector() as ready:
                ready.register(server.stdout, selectors.EVENT_READ)
                assert ready.select(8), "owned listener did not announce"
                address = json.loads(server.stdout.readline(512))["address"]
            assert re.fullmatch(r"127[.]0[.]0[.]1:[1-9][0-9]{0,4}", address)
            port = int(address.rsplit(":", 1)[1])
            assert 0 < port <= 65535

            def send(method, path, payload):
                connection = http.client.HTTPConnection("127.0.0.1", port, timeout=5)
                try:
                    connection.request(method, path, payload, {"Content-Type": "application/json"})
                    reply = connection.getresponse()
                    raw = reply.read(16385)
                    assert len(raw) <= 16384
                    return reply.status, raw
                finally:
                    connection.close()

            code, body = send("POST", PATH, fixture)
            assert code == 200 and json.loads(body) == expected["review"]
            code, body = send("POST", PATH, encode(conflict))
            assert code == 200 and json.loads(body) == expected_conflict["review"]
            assert set(json.loads(body)) == {"status", "conflicts"}
            for method, path, payload, expected_code in (
                ("POST", "/api/other", fixture, 404),
                ("GET", PATH, b"", 405),
                ("POST", PATH, b"{}", 422),
            ):
                code, body = send(method, path, payload)
                assert code == expected_code, (method, path, code)
                assert b"review" not in body and b"0007" not in body
        finally:
            if server.poll() is None:
                server.terminate()
            try:
                stdout, stderr = server.communicate(timeout=6)
            except subprocess.TimeoutExpired:
                server.kill()
                server.communicate()
                raise
        assert server.returncode == 0 and not stdout and not stderr


def check(binary, example, root, test_loopback):
    def cli(*args, body=None, error=None):
        process = subprocess.run(
            [binary, *args], cwd=root, input=body,
            stdin=subprocess.DEVNULL if body is None else None,
            capture_output=True, check=False, timeout=15,
        )
        if error is None:
            assert process.returncode == 0 and not process.stderr, args[0]
        else:
            assert process.returncode == 1 and not process.stdout, args[0]
            assert json.loads(process.stderr)["code"] == error, (args[0], process.stderr)
        return process.stdout

    source = example / "flow.loom"
    fixture = (example / "input.json").read_bytes()
    workspace = root / "reviewed.workspace.json"
    workspace.write_bytes(encode({"format": "atomloom.studio.workspace", "version": 1,
                                  "formula": source.read_text(encoding="utf-8"),
                                  "inputs": fixture.decode("utf-8")}))
    workspace_pin = digest(workspace.read_bytes())
    plan = json.loads(cli("contract-text", source))["plan_hash"]
    assert (workspace_pin, plan) == PINS[:2]
    export = ("workspace-app", workspace, "--expect-workspace", workspace_pin, "--expect-plan", plan)
    manifest = root / "app.json"
    manifest_bytes = cli(*export, "--output", "review")
    assert fixture not in manifest_bytes and b"0007" not in manifest_bytes
    manifest.write_bytes(manifest_bytes)
    app = json.loads(manifest_bytes)
    assert app["schema"] == 1 and app["name"] == "workspace-app" and set(app["operations"]) == {OP}
    assert app["routes"] == [{"method": "POST", "path": PATH, "use": OP, "format": "json", "output": "review"}]
    cli(*export, "--output", "other", error="invalid_input")
    lock = root / "app.lock.json"
    lock.write_bytes(cli("app-lock", manifest))
    lock_pin = digest(lock.read_bytes())
    assert json.loads(cli("verify-app-lock", manifest, "--lock", lock))["status"] == "unchanged"
    contract = json.loads(cli("app-contract", manifest, "--lock", lock))
    (route,) = contract["routes"]
    assert route["method"] == "POST" and route["path"] == PATH and route["plan_hash"] == plan
    assert route["request_encoding"] == "json_body" and route["response_media_type"] == "application/json"
    expected_types = {"base_csv": "string", "left_csv": "string", "right_csv": "string",
                      "columns": "array", "schema": "object", "key": "string"}
    request_schema = route["input_schema"]
    assert request_schema["type"] == "object" and request_schema["additionalProperties"] is False
    assert set(request_schema["required"]) == set(expected_types)
    assert request_schema["properties"] == {name: {"type": kind} for name, kind in expected_types.items()}
    assert contract["contract_version"] == 1
    assert route["output_schema"] == {"type": "object"}
    pins = (workspace_pin, plan, digest(manifest_bytes), lock_pin, digest(encode(contract)))
    assert pins == PINS

    def options(path=PATH, lock_sha=lock_pin):
        return (manifest, "POST", path, "--lock", lock, "--lock-sha256", lock_sha, "--expect-plan", plan)

    request = json.loads(fixture)
    admitted = json.loads(cli("app-check-request", *options(), body=fixture))
    assert admitted == {"method": "POST", "path": PATH, "plan_sha256": plan, "status": "admitted"}
    result = json.loads(cli("app-invoke", *options(), body=fixture))
    assert result == json.loads((example / "expected.json").read_bytes())

    conflict = dict(request, right_csv=request["right_csv"].replace(
        ",old,false", ",other,false").replace("0090,2,label,false", "0090,3,label,false"))
    actual = json.loads(cli("app-invoke", *options(), body=encode(conflict)))
    assert actual == json.loads((example / "expected-conflict.json").read_bytes())
    assert set(actual["review"]) == {"status", "conflicts"}
    assert all(set(row) == {"key", "reason", "fields"} for row in actual["review"]["conflicts"])

    no_right = {name: value for name, value in request.items() if name != "right_csv"}
    for bad in (no_right, dict(request, key=1), dict(request, provider="not_a_route")):
        for action in ("app-check-request", "app-invoke"):
            cli(action, *options(), body=encode(bad), error="invalid_input")
    bad_header = dict(request, base_csv=request["base_csv"].replace("sku,quantity", "quantity,sku", 1))
    assert json.loads(cli("app-check-request", *options(), body=encode(bad_header)))["status"] == "admitted"
    cli("app-invoke", *options(), body=encode(bad_header), error="invalid_input")
    cli("app-check-request", *options("/api/other"), body=fixture, error="policy_denied")
    cli("app-check-request", *options(lock_sha="0" * 64), body=fixture, error="conflict")
    cli("app-invoke", *options()[:-1], "0" * 64, body=fixture, error="conflict")
    if test_loopback:
        before = {path.name: (path.read_bytes(), path.stat().st_mtime_ns) for path in root.iterdir()}
        loopback(binary, root, manifest, lock, fixture, conflict, result, actual)
        after = {path.name: (path.read_bytes(), path.stat().st_mtime_ns) for path in root.iterdir()}
        assert before == after
    assert digest(manifest.read_bytes()) == pins[2] and digest(lock.read_bytes()) == pins[3]


if __name__ == "__main__":
    args = sys.argv[1:]
    test_loopback = len(args) == 3 and args[2] == "--loopback"
    if len(args) != 2 and not test_loopback:
        raise SystemExit("usage: check.py STOCK_ATOMLOOM THREE_CSV_EXAMPLE_DIR [--loopback]")
    binary, example = (Path(arg).resolve(strict=True) for arg in args[:2])
    with TemporaryDirectory(prefix="atomloom-three-csv-api-") as temp:
        check(binary, example, Path(temp), test_loopback)
    transport = "CLI and isolated HTTP" if test_loopback else "CLI"
    print(f"Locked three-CSV API ({transport}): exact merge/conflict and refusals.")
