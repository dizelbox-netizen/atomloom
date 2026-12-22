"""Check real pure app replay through the built CLI without opening a socket."""
import json
from pathlib import Path
import subprocess
import sys

cli, root, packs, scratch = map(Path, sys.argv[1:])
manifest = root / "app.json"
suite = root / "replay.json"
lookup = ["--pinned-pack", packs / "lookup.pack.json", "63bb081c796227b39fcda254a9918b53a86e1eeb3866224970a30c5eb817af7e"]
mapper = ["--pinned-pack", packs / "mapper.pack.json", "9d88e9c3162549f85ecc313186bf43fb470e5d6ab8f1a621bb44defd232f77fd"]


def cli_json(*args, error=None):
    out = subprocess.run([cli, *args], capture_output=True, timeout=20)
    if error:
        if out.returncode != 1 or out.stdout or json.loads(out.stderr)["code"] != error:
            raise SystemExit("Wrong replay validation error")
        return None
    if out.returncode or out.stderr:
        raise SystemExit(f"App command failed: {out.stderr!r}")
    return json.loads(out.stdout)


def replay(file, *flags, error=None):
    return cli_json("replay-app", manifest, file, *flags, error=error)


pinned = cli_json("check-app", manifest, *lookup, *mapper)
legacy = cli_json("check-app", manifest, "--pack", lookup[1], "--pack", mapper[1])
if pinned != legacy:
    raise SystemExit("Pin mode changed a compatible app plan")
if replay(suite, *lookup, *mapper) != {"passed": True, "cases": 3, "mismatches": []}:
    raise SystemExit("Local replay did not pass all expected responses")
replay(suite, *mapper, *lookup, error="invalid_version")
replay(suite, *lookup[:2], "0" * 64, *mapper, error="conflict")
replay(suite, "--pack", lookup[1], "0" * 64, error="invalid_input")
cases = json.loads(suite.read_bytes())
cases["cases"][0]["expected"][0]["value"]["amount"] -= 1
mixed = scratch / "changed-app-replay.json"
mixed.write_text(json.dumps(cases), encoding="utf-8")
if replay(mixed, *lookup, *mapper) != {"passed": False, "cases": 3, "mismatches": [1]}:
    raise SystemExit("One-off exact-integer difference was not isolated")
cases["cases"][2]["target"] = "https://replay.invalid/not-a-local-path"
mixed.write_text(json.dumps(cases), encoding="utf-8")
replay(mixed, *lookup, *mapper, error="invalid_input")
print("App replay: exact pinned plan, 3/3 HTTP-handler cases, exact near-int mismatch detected; no socket.")

# Lock generation and verification compile, but never launch the app.
from hashlib import sha256

lock = cli_json("app-lock", manifest, *lookup, *mapper)
if (set(lock) != {"schema", "profile", "manifest_sha256", "pack_sha256", "operations", "routes"}
        or lock["schema"] != 1 or lock["profile"] != "local-app-v1"
        or lock["manifest_sha256"] != sha256(manifest.read_bytes()).hexdigest()
        or lock["pack_sha256"] != [lookup[2], mapper[2]]):
    raise SystemExit("Lock did not identify the exact app source and ordered pack pins")
pin_file = scratch / "local-app-plan-lock.json"
pin_file.write_text(json.dumps(lock), encoding="utf-8")
saved = pin_file.read_bytes()
if cli_json("verify-app-lock", manifest, "--lock", pin_file, *lookup, *mapper) != {
        "status": "unchanged", "changed": []}:
    raise SystemExit("Original lock did not verify")
if replay(suite, "--lock", pin_file, *lookup, *mapper) != {"passed": True, "cases": 3, "mismatches": []}:
    raise SystemExit("Locked replay did not match")
copied = scratch / "changed-workbench-app.json"
copied.write_bytes(manifest.read_bytes() + b" ")
if cli_json("verify-app-lock", copied, "--lock", pin_file, *lookup, *mapper) != {
        "status": "changed", "changed": ["manifest"]}:
    raise SystemExit("Whitespace-only manifest drift did not affect the byte pin alone")
cli_json("replay-app", copied, suite, "--lock", pin_file, *lookup, *mapper, error="conflict")
if saved != pin_file.read_bytes():
    raise SystemExit("Lock verification modified the supplied lock")
print("App lock: unchanged verifies and replays; manifest byte drift detected and locked replay refuses.")
