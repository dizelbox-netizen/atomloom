"""Opt-in test for the built locked server; only ephemeral IPv4 loopback."""
import http.client
import json
from pathlib import Path
import socket
import subprocess
import sys
import tempfile
import time

cli, fixture, packs = (Path(x).resolve(strict=True) for x in sys.argv[1:])
manifest = fixture / "app.json"
flags = [
    "--pinned-pack", packs / "lookup.pack.json", "63bb081c796227b39fcda254a9918b53a86e1eeb3866224970a30c5eb817af7e",
    "--pinned-pack", packs / "mapper.pack.json", "9d88e9c3162549f85ecc313186bf43fb470e5d6ab8f1a621bb44defd232f77fd",
]
with tempfile.TemporaryDirectory(prefix="atomloom-locked-local-") as directory:
    root = Path(directory)
    lock = root / "app.lock.json"
    lock.write_bytes(subprocess.run([cli, "app-lock", manifest, *flags], cwd=root, check=True,
                                    capture_output=True, timeout=12).stdout)
    changed = root / "changed.json"
    changed.write_bytes(manifest.read_bytes() + b" ")

    # If a drifting app attempted to listen here it would hit the occupied
    # scratch listener, not return the required lock conflict.
    with socket.socket(socket.AF_INET) as guard:
        guard.bind(("127.0.0.1", 0))
        guard.listen(1)
        port = guard.getsockname()[1]
        addr = f"127.0.0.1:{port}"
        rejected = subprocess.run([cli, "serve", changed, "--lock", lock, "--addr", addr, *flags],
                                  cwd=root, capture_output=True, timeout=8)
        if (rejected.returncode != 1 or rejected.stdout
                or json.loads(rejected.stderr).get("code") != "conflict"):
            raise SystemExit("Drifting app did not fail before the requested bind")

    job = subprocess.Popen([cli, "serve", manifest, "--lock", lock, "--addr", addr, *flags],
                           cwd=root, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    payload = (fixture / "input.json").read_bytes()
    expected = json.loads((fixture / "expected.json").read_bytes())
    try:
        for _ in range(40):
            if job.poll() is not None:
                raise SystemExit("Locked app stopped before responding")
            conn = http.client.HTTPConnection("127.0.0.1", port, timeout=0.5)
            try:
                conn.request("POST", "/api/check", body=payload, headers={"Content-Type": "application/json"})
                rsp = conn.getresponse()
                raw = rsp.read(1 << 16)
            except (OSError, http.client.HTTPException):
                time.sleep(0.05)
                continue
            finally:
                conn.close()
            actual = json.loads(raw)
            if (rsp.status != 200 or actual != expected
                    or any(type(row["value"]["amount"]) is not int for row in actual)
                    or job.poll() is not None):
                raise SystemExit("Locked app returned a wrong or inexact response")
            break
        else:
            raise SystemExit("Locked loopback app did not respond in time")
    finally:
        if job.poll() is None:
            job.terminate()
        try:
            job.communicate(timeout=6)
        except subprocess.TimeoutExpired:
            job.kill()
            job.communicate()
print("Locked loopback serve: manifest drift blocked before bind; exact verified app returned both int64 bounds.")
