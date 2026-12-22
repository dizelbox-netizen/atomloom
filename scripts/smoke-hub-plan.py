"""Exercise dependency diagnostics through the built CLI using exact public fixture pins."""
import json
from pathlib import Path
import subprocess
import sys

cli, fixture = map(Path, sys.argv[1:])
lookup = ["--pack", fixture / "lookup.pack.json", "63bb081c796227b39fcda254a9918b53a86e1eeb3866224970a30c5eb817af7e"]
mapper = ["--pack", fixture / "mapper.pack.json", "9d88e9c3162549f85ecc313186bf43fb470e5d6ab8f1a621bb44defd232f77fd"]


def probe(*args):
    return subprocess.run([cli, "hub-plan", *args], capture_output=True, timeout=20)


def report(*args):
    result = probe(*args)
    if result.returncode or result.stderr:
        raise SystemExit("valid hub-plan request failed")
    return json.loads(result.stdout)


ready = report(*mapper, *lookup)
if ready != report(*lookup, *mapper):
    raise SystemExit("Hub plan depends on argument order")
if not ready["ready"] or ready["order"] != ["local.lookup@1.0.0", "local.mapper@1.0.0"] or ready["issues"]:
    raise SystemExit("Hub did not produce the expected safe dependency order")
missing = report(*mapper)
if missing["ready"] or missing["order"] or missing["issues"] != [{
    "pack": "local.mapper@1.0.0", "operation": "local.mapper.item@1.0.0",
    "required": "local.lookup.read@1.0.0", "stage": "resolve", "code": "invalid_version"
}]:
    raise SystemExit("Hub did not report the exact missing dependency")
bad = probe(*lookup[:2], "0" * 64)
if bad.returncode != 1 or bad.stdout or json.loads(bad.stderr)["code"] != "conflict":
    raise SystemExit("Hub did not reject a mismatched manifest pin")
print("Hub plan: reversed inputs produce dependency order; missing operation reported; bad pin rejected.")
