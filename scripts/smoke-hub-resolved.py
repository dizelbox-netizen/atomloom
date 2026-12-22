"""Compare ordered, resolved, and detached local Hub execution."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli, fixture = (Path(arg).resolve(strict=True) for arg in sys.argv[1:])
lookup = ("--pack", fixture / "lookup.pack.json",
          "63bb081c796227b39fcda254a9918b53a86e1eeb3866224970a30c5eb817af7e")
mapper = ("--pack", fixture / "mapper.pack.json",
          "9d88e9c3162549f85ecc313186bf43fb470e5d6ab8f1a621bb44defd232f77fd")
name = "local.mapper.item@1.0.0"


def run(*args, reject=None):
    r = subprocess.run([cli, *args], capture_output=True, timeout=15)
    if reject:
        assert r.returncode == 1 and not r.stdout
        assert json.loads(r.stderr)["code"] == reject
        return
    assert not r.returncode and not r.stderr
    return json.loads(r.stdout)


def call(*args, reject=None, operation=name):
    return run("hub-run", operation, *args, reject=reject)


with tempfile.TemporaryDirectory(prefix="atomloom-hub-resolved-") as scratch:
    artifact = run("hub-export", name, *mapper, *lookup)
    assert artifact == run("hub-export", name, *lookup, *mapper)
    assert set(artifact["definitions"]) == {"local.lookup.read@1.0.0"}
    document = Path(scratch) / "mapper.loom.json"
    document.write_text(json.dumps(artifact), encoding="utf-8")
    contract = run("contract", document)
    assert contract["input_schema"]["properties"]["item"] == {"type": "object"}
    source = subprocess.run([cli, "render-text", document], capture_output=True, timeout=15)
    assert not source.returncode and not source.stderr and source.stdout.startswith(b"loom bundle 1;")
    loom = Path(scratch) / "mapper.loom"
    loom.write_bytes(source.stdout)
    assert run("contract-text", loom) == contract
    inputs = Path(scratch) / "item.json"
    for n in (-(1 << 63), (1 << 63) - 1):
        inputs.write_text(json.dumps({"item": {"amount": n}}), encoding="utf-8")
        manual = call(*lookup, *mapper, "--input", inputs)
        resolved = call("--resolve-order", *mapper, *lookup, "--input", inputs)
        detached = run("run", document, "--input", inputs)
        reopened = run("run-text", loom, "--input", inputs)
        assert manual == resolved == detached == reopened == {"amount": n}
    none = Path(scratch) / "missing.json"
    call(*mapper, *lookup, "--input", none, reject="invalid_version")
    call("--resolve-order", *mapper, "--input", none, reject="invalid_version")
    run("hub-export", name, *mapper, reject="invalid_version")
    call("--resolve-order", *mapper[:2], "0" * 64, *lookup, "--input", none, reject="conflict")
    call("--resolve-order", *mapper, *lookup, "--input", none,
         operation="local.mapper.missing@1.0.0", reject="invalid_version")
print("Resolved local Hub: reversed, ordered, and exported standalone runs agree at both int64 bounds; rejects before input.")
