"""Verify an exact locked MCP tool as an editable local Studio workspace."""
import argparse
import hashlib
import json
from pathlib import Path
import runpy
import subprocess
import tempfile

PLAN = "11209284eed38a3d01c2bb8ba8c5b7c696486d2e0c2ca82dd8963e0dd9c7cf15"
APP_PIN = "c819978e4a170adcaa06d99050f1de288ad459837d0a670da3b1c6c042dad294"
WORKSPACE_PIN = "3bb1c28fa687a37ee1e263690aa67073534ae0a412a32a534470891fe5e6ed0e"
ATOM = "time.capacity_violations@1.0.0"
INPUT = {"capacity": 9223372036854775806, "window": {"start": 0, "end": 8},
         "demands": [{"start": 0, "end": 4, "units": 9223372036854775807},
                     {"start": 4, "end": 8, "units": 9223372036854775807}]}
EXPECTED = {"rows": [{"start": 0, "end": 8, "demand": 9223372036854775807,
                      "capacity": 9223372036854775806, "excess": 1}]}


def require(ok, message):
    if not ok:
        raise SystemExit(message)


def encode(value):
    return json.dumps(value, ensure_ascii=False, indent=2, allow_nan=False).encode() + b"\n"


def pin(value):
    return hashlib.sha256(value).hexdigest()


def native(binary, work, *args, failure=None):
    result = subprocess.run([binary, *args], cwd=work, stdin=subprocess.DEVNULL,
                            capture_output=True, timeout=15, check=False)
    if failure:
        require(result.returncode and not result.stdout and
                json.loads(result.stderr)["code"] == failure, "Missing native refusal")
    else:
        require(result.returncode == 0 and not result.stderr, "Native CLI check failed")
    require(len(result.stdout) <= (256 << 10), "Oversize synthetic result")
    return result.stdout


def verify(binary, repo, work):
    protocol = runpy.run_path(str(repo / "examples/locked-mcp-tool/check.py"))
    manifest = repo / "examples/workbench-capacity-app/app.json"
    lock = manifest.parent / "app.lock.json"
    raw = manifest.read_bytes()
    require(pin(raw) == APP_PIN and pin(lock.read_bytes()) == protocol["LOCK_SHA"],
            "Unreviewed app or lock bytes")
    operation = protocol["decode"](raw)["operations"]["demo.capacity.violations@1.0.0"]
    require(len(operation["steps"]) == 1 and operation["steps"][0]["use"] == ATOM,
            "Workspace is not the declared exposed stock formula")
    portable = work / "flow.json"
    portable.write_bytes(encode(operation))
    source = native(binary, work, "render-text", portable).decode("utf-8")
    require(source.count(ATOM) == 1, "Missing visible stock atom")
    document = {"format": "atomloom.studio.workspace", "version": 1,
                "formula": source, "inputs": encode(INPUT).decode("utf-8")}
    workspace_bytes = (repo / "examples/locked-mcp-studio/capacity.workspace.json").read_bytes()
    require(pin(workspace_bytes) == WORKSPACE_PIN and workspace_bytes == encode(document),
            "Checked-in workspace differs from the independently rendered reviewed formula or input")
    workspace = work / "workspace.json"
    workspace.write_bytes(workspace_bytes)
    workspace_pin = pin(workspace_bytes)
    checked = protocol["decode"](native(binary, work, "check-workspace", workspace,
                                         "--expect-workspace", workspace_pin))
    require(checked.get("plan_hash") == PLAN, "Studio did not compile the exact exposed plan")
    local = protocol["decode"](native(binary, work, "run-workspace", workspace, "--expect-plan", PLAN,
                                       "--expect-workspace", workspace_pin))

    initialized, result = protocol["replies"](protocol["session"](
        protocol["argv"](binary, manifest, lock), work,
        protocol["init"](), protocol["INITIALIZED"], protocol["call"]("same-input", arguments=INPUT)
    ), ("init", "same-input"))
    protocol["check_init"](initialized)
    protocol["check_success"](result)
    require(local == EXPECTED == result["result"]["structuredContent"] ==
            protocol["decode"](result["result"]["content"][0]["text"]), "Result parity failed")
    require(all(type(v) is int for v in local["rows"][0].values()), "Lost exact integers")

    native(binary, work, "run-workspace", workspace, "--expect-plan", "0" * 64,
           "--expect-workspace", workspace_pin, failure="invalid_version")
    changed = work / "changed.json"
    changed.write_bytes(encode({**document, "inputs": encode({**INPUT, "capacity": 1}).decode()}))
    native(binary, work, "run-workspace", changed, "--expect-plan", PLAN,
           "--expect-workspace", workspace_pin, failure="conflict")
    changed.write_bytes(encode({**document, "formula": source.replace("formula violations;", "formula different;")}))
    require(changed.read_bytes() != workspace_bytes, "Could not construct an edited plan")
    native(binary, work, "run-workspace", changed, "--expect-plan", PLAN, failure="invalid_version")
    return workspace_bytes


def main():
    options = argparse.ArgumentParser(description=__doc__)
    options.add_argument("binary", type=Path)
    options.add_argument("--workspace-out", type=Path, help="save verified Studio workspace as a new file")
    args = options.parse_args()
    repo = Path(__file__).resolve().parents[2]
    binary = args.binary.resolve(strict=True)
    with tempfile.TemporaryDirectory(prefix="atomloom-mcp-studio-proof-") as folder:
        workspace = verify(binary, repo, Path(folder))
    if args.workspace_out is not None:
        try:
            with args.workspace_out.open("xb") as out:
                out.write(workspace)
        except FileExistsError:
            raise SystemExit("Workspace destination already exists") from None
    print("Locked MCP and Studio workspace reproduce exactly one capacity row, with excess 1.")


if __name__ == "__main__":
    main()
