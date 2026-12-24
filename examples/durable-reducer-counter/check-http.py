"""Check a pinned stock CLI's durable reducer in owned local processes.

Only synthetic fixtures, an owned private temporary Store and exact numeric
127.0.0.1 loopback requests are used. No existing server, user Store, remote
network, token supplied by a user, or external effect is involved.
"""
import argparse
from concurrent.futures import ThreadPoolExecutor
import hashlib
import http.client
import json
import os
from pathlib import Path
import re
import secrets
import select
import subprocess
import tempfile
import time

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("binary")
parser.add_argument("--sha256", required=True)
args = parser.parse_args()
binary = Path(args.binary).resolve(strict=True)
sha = lambda raw: hashlib.sha256(raw).hexdigest()
assert re.fullmatch(r"[0-9a-f]{64}", args.sha256)
assert sha(binary.read_bytes()) == args.sha256, "binary pin mismatch"
here = Path(__file__).resolve().parent
text = here / "flow.loom"
portable = here / "flow.loom.json"
initial = here / "initial.json"
first = (here / "request-first.json").read_bytes()
second = (here / "request-second.json").read_bytes()
assert sha(initial.read_bytes()) == "3108e15dfc911f1a730106ee1e44c941639e0b7add838d095680425e86d086c3"
assert sha(first) == "f571e0b30f2509f3d08655bf972897407b852830d040bc0eb5aa7e37f07ebc01"
assert sha(second) == "80e8caf9ec4e6faa1e4b8c5d7f346008cb3ee69c8470cf78584b02644810d482"


def native(*argv):
    return subprocess.run([binary, *argv], capture_output=True, timeout=15, stdin=subprocess.DEVNULL)


def contract(cmd, formula):
    run = native(cmd, formula)
    assert run.returncode == 0 and not run.stderr
    p = json.loads(run.stdout)["plan_hash"]
    assert re.fullmatch(r"[0-9a-f]{64}", p)
    return p


pin = contract("contract-text", text)
assert pin == contract("contract", portable)


def expected(id_, body, ordinal, result):
    return json.dumps(
        {"schema": 1, "request_id": id_, "request_sha256": sha(body),
         "plan_sha256": pin, "ordinal": ordinal, "result": result},
        separators=(",", ":"),
    ).encode()


with tempfile.TemporaryDirectory(prefix="atomloom-owned-reducer-") as scratch:
    directory = Path(scratch)
    store = directory / "store"
    token_file = directory / "token"
    # Test-only randomly generated bearer remains in the private file and
    # client memory, never an argv value or printed evidence.
    token = secrets.token_hex(32)
    fd = os.open(token_file, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(fd, "wb") as f:
        f.write((token + "\n").encode("ascii"))
    owner = [
        "--store", store, "--initial", initial, "--expect-plan", pin,
        "--expect-initial", sha(initial.read_bytes()), "--max-receipts", "2",
        "--token-file", token_file, "--addr", "127.0.0.1:0",
    ]
    wrong = owner.copy()
    wrong[wrong.index("--expect-plan") + 1] = "0" * 64
    refusal = native("app-serve-reducer", text, *wrong)
    assert refusal.returncode == 1 and not refusal.stdout and not store.exists()
    assert json.loads(refusal.stderr)["code"] == "conflict" and token.encode() not in refusal.stderr

    def start(formula):
        proc = subprocess.Popen(
            [binary, "app-serve-reducer", formula, *owner], stdin=subprocess.DEVNULL,
            stdout=subprocess.PIPE, stderr=subprocess.PIPE,
        )
        try:
            deadline = time.monotonic() + 10
            line = b""
            while not line.endswith(b"\n"):
                left = deadline - time.monotonic()
                assert left > 0 and len(line) < 256, "owned server did not announce"
                ready, _, _ = select.select([proc.stdout], [], [], left)
                assert ready, "owned server announcement timeout"
                chunk = os.read(proc.stdout.fileno(), 256 - len(line))
                assert chunk, "owned server exited before announcement"
                line += chunk
            assert len(line) < 256 and token.encode() not in line
            announcement = json.loads(line)
            assert list(announcement) == ["address"]
            assert re.fullmatch(r"127\.0\.0\.1:[1-9][0-9]{0,4}", announcement["address"])
            port = int(announcement["address"].split(":")[1])
            assert 1 <= port <= 65535
            return proc, port
        except BaseException:
            proc.kill()
            proc.communicate(timeout=5)
            raise

    def stop(proc, abrupt=True):
        if abrupt:
            proc.kill()
        else:
            proc.terminate()
        try:
            tail, errors = proc.communicate(timeout=5)
        except subprocess.TimeoutExpired:
            proc.kill()
            proc.communicate(timeout=5)
            raise
        if not abrupt:
            assert proc.returncode == 0, "owned replacement did not stop gracefully"
        assert not tail and token.encode() not in errors

    def request(port, key, body, *, auth=None, duplicate_auth=False, origin=None, host=None, method="POST", path="/api/apply", discard=False):
        if auth is None:
            auth = "Bearer " + token
        c = http.client.HTTPConnection("127.0.0.1", port, timeout=8)
        try:
            c.putrequest(method, path, skip_host=True, skip_accept_encoding=True)
            c.putheader("Host", host or f"127.0.0.1:{port}")
            if auth:
                c.putheader("Authorization", auth)
            if duplicate_auth:
                c.putheader("Authorization", auth)
            if origin:
                c.putheader("Origin", origin)
            c.putheader("Idempotency-Key", key)
            c.putheader("Content-Type", "application/json")
            c.putheader("Content-Length", str(len(body)))
            c.endheaders(body)
            response = c.getresponse()
            if discard:
                return response.status, b""
            raw = response.read((256 << 10) + 1)
            assert len(raw) <= 256 << 10 and token.encode() not in raw
            assert response.getheader("Access-Control-Allow-Origin") is None
            return response.status, raw
        finally:
            c.close()

    def snapshot(revision):
        raw = (store / "state.json").read_bytes()
        envelope = json.loads(raw)
        assert envelope["Body"]["Revision"] == revision
        assert token.encode() not in raw
        return raw

    proc, port = start(text)
    try:
        before = snapshot(0)
        assert request(port, "one", first, auth="")[0] == 401
        assert request(port, "one", first, auth="Bearer " + "0" * 64)[0] == 401
        assert request(port, "one", first, duplicate_auth=True)[0] == 401
        assert request(port, "one", first, host="spoof.invalid")[0] == 403
        assert request(port, "one", first, origin="https://example.invalid")[0] == 403
        assert request(port, "one", first, origin=f"http://127.0.0.1:{port}")[0] == 403
        assert request(port, "one", first, method="GET")[0] == 405
        assert request(port, "one", first, path="/api/state")[0] == 404
        assert request(port, "one", b"x" * ((256 << 10) + 1))[0] == 413
        assert snapshot(0) == before
        assert request(port, "one", first, discard=True)[0] == 200
        committed = snapshot(1)
    finally:
        stop(proc)

    # Reopen with the independently compiled portable representation.
    proc, port = start(portable)
    try:
        assert request(port, "one", first) == (200, expected("one", first, 1, 2))
        assert request(port, "one", second)[0] == 409
        assert snapshot(1) == committed
        with ThreadPoolExecutor(max_workers=4) as pool:
            replies = list(pool.map(lambda _: request(port, "two", second), range(4)))
        assert replies == [(200, expected("two", second, 2, 5))] * 4
        committed = snapshot(2)
        assert request(port, "three", first)[0] == 413
        assert request(port, "one", first) == (200, expected("one", first, 1, 2))
        assert snapshot(2) == committed
    finally:
        stop(proc, abrupt=False)
    assert snapshot(2) == committed

print("PASS owned native reducer HTTP: preflight/auth/authority/caps, lost reply restart, exact text/JSON pins, parallel duplicate single commit, old replay; no external service.")
