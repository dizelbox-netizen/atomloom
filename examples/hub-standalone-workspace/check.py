"""Compile/transport a reviewed local Hub plan, then separately test it."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
PACKS = (
    ("mapper.pack.json", "9d88e9c3162549f85ecc313186bf43fb470e5d6ab8f1a621bb44defd232f77fd"),
    ("lookup.pack.json", "63bb081c796227b39fcda254a9918b53a86e1eeb3866224970a30c5eb817af7e"),
)
PLAN = "b0ae8767cef2046083a9816f9fce297f97bfcc5449fb3f9596b0064abdaeb8a3"
OP = "local.mapper.item@1.0.0"
INPUT = b'{ "item" : { "id" : "fixture", "amount" : 9223372036854775807 } }\r\n'


def require(ok, error):
    if not ok:
        raise SystemExit(error)


def proof(binary, scratch):
    def call(*args, code=None):
        result = subprocess.run([binary, *args], cwd=scratch, stdin=subprocess.DEVNULL,
                                capture_output=True, timeout=15, check=False)
        if code is not None:
            require(result.returncode == 1 and not result.stdout
                    and json.loads(result.stderr).get("code") == code, "Export failed to reject")
            return b""
        require(result.returncode == 0 and not result.stderr, "Native command failed")
        return result.stdout

    opts, copies = [], []
    for name, pin in PACKS:
        p = scratch / name
        p.write_bytes((HERE.parent / "pinned-map" / name).read_bytes())
        copies.append(p)
        opts.extend(("--pack", p, pin))
    sample = scratch / "sample.json"
    sample.write_bytes(INPUT)
    wrong = scratch / "invalid.json"
    wrong.write_bytes(b'{"wrong":{"amount":9223372036854775807}}')
    export = ["hub-export", OP, *opts]
    raw = call(*export)
    ws = call(*export, "--expect-plan", PLAN, "--workspace-inputs", sample)
    require(ws == (HERE / "pinned-map.workspace.json").read_bytes(),
            "Checked-in workspace does not match an exact fresh export")
    value = json.loads(ws)
    require(value.keys() == {"format", "version", "formula", "inputs"}
            and value["format"] == "atomloom.studio.workspace" and value["version"] == 1
            and value["formula"].encode() + b"\n" == raw and value["inputs"].encode() == INPUT,
            "Workspace did not preserve the exact portable document or typed input")
    require(call(*export) == raw, "Default export format changed after opt-in")
    call(*export, "--expect-plan", "0" * 64, "--workspace-inputs", scratch / "missing.json", code="conflict")
    call(*export, "--expect-plan", PLAN, "--workspace-inputs", wrong, code="invalid_input")
    call(*export, "--workspace-inputs", sample, code="invalid_input")
    path = scratch / "workspace.json"
    path.write_bytes(ws)
    for source in (*copies, sample, wrong):
        source.unlink()
    # These commands have no prerequisite manifests. The check is compile-only;
    # the following synthetic run is explicit and independently asserted.
    checked = json.loads(call("check-workspace", path))
    require(checked.get("plan_hash") == PLAN, "Independent workspace check disagreed with reviewed plan")
    ran = call("run-workspace", path, "--expect-plan", PLAN)
    require(ran == b'{"amount":9223372036854775807}\n', "Exact standalone execution disagreed")


if __name__ == "__main__":
    require(len(sys.argv) == 2, "usage: check.py /absolute/path/to/trusted/atomloom")
    cli = Path(sys.argv[1]).resolve(strict=True)
    with tempfile.TemporaryDirectory(prefix="atomloom-hub-workspace-") as tmp:
        proof(cli, Path(tmp))
    print("Hub workspace: exact portable bytes and MaxInt64, stale/wrong input refusal, no packs needed after export.")
