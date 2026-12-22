"""Verify the public SQLite index audit after a committed reply is lost.

Run with an installed AtomLoom Python SDK and an explicit native CLI and
examples/sqlite-index-audit directory. No browser, private store or network.
"""
from argparse import ArgumentParser
from hashlib import sha256
import importlib.util
import json
from pathlib import Path
import secrets
import subprocess
import sysconfig
from tempfile import TemporaryDirectory

import atomloom
from atomloom import Engine, EngineError


def run_witness(binary: Path, example: Path, root: Path) -> None:
    spec = importlib.util.spec_from_file_location("sqlite_index_fixture", example / "check.py")
    assert spec and spec.loader
    fixture = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(fixture)

    source = (example / "flow.loom").read_text(encoding="utf-8")
    sample = (example / "input.json").read_bytes().decode("utf-8")
    workspace = {
        "format": "atomloom.studio.workspace",
        "version": 1,
        "formula": source,
        "inputs": sample,
    }
    workspace_bytes = (json.dumps(workspace, ensure_ascii=False, indent=2) + "\n").encode("utf-8")
    assert sha256(workspace_bytes).hexdigest() == "4a59f3ee7e3162635a05f89d2e79679b1ad6e12bb827471363d8fd9ce8c9d7f4"
    assert (example / "AtomLoom-Saved-SQLite-Index-Audit-Workspace.json").read_bytes() == workspace_bytes
    decoded = json.loads(workspace_bytes)
    flow, data = root / "editable.loom", root / "exact-inputs.json"
    flow.write_bytes(decoded["formula"].encode("utf-8"))
    data.write_bytes(decoded["inputs"].encode("utf-8"))
    assert flow.read_bytes() == (example / "flow.loom").read_bytes()
    assert json.loads(sample) == fixture.inputs(fixture.capture("old"), fixture.capture("new"))
    expected = fixture.expected()
    assert json.loads((example / "expected.json").read_bytes()) == expected

    def cli(*args, failure=None, discard=False):
        process = subprocess.run(
            [binary, *args],
            cwd=root,
            stdin=subprocess.DEVNULL,
            stdout=subprocess.DEVNULL if discard else subprocess.PIPE,
            stderr=subprocess.PIPE,
            timeout=12,
        )
        if failure is not None:
            assert process.returncode == 1 and not process.stdout
            assert json.loads(process.stderr)["code"] == failure
            return None
        assert process.returncode == 0 and not process.stderr
        return None if discard else json.loads(process.stdout)

    plan = "ff94576aa44ad83fbef7be86582b9cc8501ce2acfff1fadf087027c00c21c66d"
    assert cli("contract-text", flow)["plan_hash"] == plan
    assert cli("run-text", flow, "--input", data) == expected

    run_id = "sqlite-index-audit"
    nonce = root / "nonce"
    nonce.write_text(secrets.token_hex(32), encoding="ascii")
    store = root / "owner-store"
    identity = ["--id", run_id, "--expect-plan", plan]
    admission = [
        flow, *identity, "--input", data, "--nonce-file", nonce,
        "--steps", "24", "--bytes", "65536", "--retries", "1",
        "--timeout-ms", "2000", "--workers", "1",
    ]
    review = cli("checkpoint-task-review", *admission)
    assert (review["revision"], review["total"]) == (0, 3)
    assert not store.exists()
    task = review["task_sha256"]
    wrong = "0" * 64
    common = ["--store", store, *identity, "--expect-task"]

    def advance(revision, pin=task, **options):
        return cli(
            "checkpoint-task-advance", flow, *common, pin,
            "--revision", str(revision), **options,
        )

    start = cli("checkpoint-task-start", *admission, "--store", store, "--expect-task", task)
    assert (start["revision"], start["completed"], start["total"]) == (1, 0, 3)
    # An actual advance commits. Only its delivery is discarded, not the process.
    advance(1, discard=True)

    engine = Engine(binary)

    def status(pin=task):
        return engine.checkpoint_task_status(store, run_id, expect_plan=plan, expect_task=pin)

    def result(revision, pin=task):
        return engine.checkpoint_task_result(
            store, run_id, expect_plan=plan, expect_task=pin, expect_revision=revision,
        )

    def expect_failure(action, code):
        try:
            action()
        except EngineError as error:
            assert error.code == code, (error.code, code)
        else:
            raise AssertionError(f"Expected {code}")

    def snapshot():
        return {path.name: (path.read_bytes(), path.stat().st_mtime_ns) for path in store.iterdir()}

    frozen = snapshot()
    recovered = status()
    assert (recovered.revision, recovered.completed, recovered.total, recovered.done) == (2, 1, 3, False)
    for _ in range(2):
        advance(1, failure="conflict")
        advance(2, wrong, failure="conflict")
        expect_failure(lambda: status(wrong), "conflict")
        expect_failure(lambda: result(2), "source_unavailable")
        assert snapshot() == frozen

    assert advance(2)["revision"] == 3
    assert advance(3)["revision"] == 4
    frozen = snapshot()
    final = result(4)
    assert (final.revision, final.completed, final.total, final.done) == (4, 3, 3, True)
    assert final.result == expected
    assert cli("checkpoint-task-result", *common, task, "--revision", "4")["result"] == expected
    for _ in range(2):
        expect_failure(lambda: result(3), "conflict")
        expect_failure(lambda: result(4, wrong), "conflict")
        assert snapshot() == frozen
    assert nonce.read_bytes() not in (store / "state.json").read_bytes()

    print("SQLite index audit: 3 steps; recovered committed revision 2; final revision 4 matches SQLite oracle.")


def main() -> None:
    parser = ArgumentParser(description=__doc__)
    parser.add_argument("cli", type=Path)
    parser.add_argument("example", type=Path)
    args = parser.parse_args()
    package = Path(atomloom.__file__).resolve()
    if not any(package.is_relative_to(Path(sysconfig.get_path(kind)).resolve())
               for kind in ("purelib", "platlib")):
        parser.error("Run this checker with an installed AtomLoom Python SDK.")
    with TemporaryDirectory(prefix="atomloom-sqlite-checkpoint-") as scratch:
        run_witness(args.cli.resolve(strict=True), args.example.resolve(strict=True), Path(scratch))


if __name__ == "__main__":
    main()
