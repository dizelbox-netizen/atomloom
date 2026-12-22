"""Verify the public PCM16 WAV clip after a committed reply is lost.

Run with an installed AtomLoom Python SDK and an explicit native CLI and
examples/local-pcm16-excerpt directory. No browser, existing private store, audio playback, or network.
"""
from argparse import ArgumentParser
from base64 import b64decode, b64encode
from io import BytesIO
import struct
import wave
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
    spec = importlib.util.spec_from_file_location("pcm16_clip_fixture", example / "check.py")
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
    assert sha256(workspace_bytes).hexdigest() == "dec8c32e64c98d973430781e4929619de3649001b97c54eb833ca1a7091099ee"
    assert (example / "AtomLoom-Synthetic-PCM16-Clip-Workspace.json").read_bytes() == workspace_bytes
    decoded = json.loads(workspace_bytes)
    flow, data = root / "editable.loom", root / "exact-inputs.json"
    flow.write_bytes(decoded["formula"].encode("utf-8"))
    data.write_bytes(decoded["inputs"].encode("utf-8"))
    assert flow.read_bytes() == (example / "flow.loom").read_bytes()
    frames = fixture.SAMPLES[2]
    clipped_frames = frames[1:4]
    rate = 48000
    original = fixture.pcm(frames, 2, rate)
    clipped = fixture.pcm(clipped_frames, 2, rate)
    assert json.loads(sample) == {
        "data": b64encode(original).decode("ascii"), "start_frame": 1, "end_frame": 4,
    }
    common = {"rate_hz": rate, "channels": 2, "bits_per_sample": 16}
    expected = {
        "source": {**common, "frames": 5},
        "clip_base64": b64encode(clipped).decode("ascii"),
        "excerpt": {**common, "frames": 3},
    }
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

    plan = "4dd4fca287b5c943359ed37beaebdbf77e689b0793f32ce88095a5859c435758"
    assert cli("contract-text", flow)["plan_hash"] == plan
    assert cli("run-text", flow, "--input", data) == expected

    run_id = "pcm16-clip"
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
    final_wave = b64decode(final.result["clip_base64"], validate=True)
    assert final_wave == clipped
    with wave.open(BytesIO(final_wave), "rb") as reader:
        assert reader.getparams()[:4] == (2, 2, rate, 3)
        assert struct.unpack("<6h", reader.readframes(3)) == tuple(
            sample for frame in clipped_frames for sample in frame
        )
    assert cli("checkpoint-task-result", *common, task, "--revision", "4")["result"] == expected
    for _ in range(2):
        expect_failure(lambda: result(3), "conflict")
        expect_failure(lambda: result(4, wrong), "conflict")
        assert snapshot() == frozen
    assert nonce.read_bytes() not in (store / "state.json").read_bytes()

    print("PCM16 clip: 3 steps; recovered revision 2; final revision 4 matches independent WAV bytes and samples.")


def main() -> None:
    parser = ArgumentParser(description=__doc__)
    parser.add_argument("cli", type=Path)
    parser.add_argument("example", type=Path)
    args = parser.parse_args()
    package = Path(atomloom.__file__).resolve()
    if not any(package.is_relative_to(Path(sysconfig.get_path(kind)).resolve())
               for kind in ("purelib", "platlib")):
        parser.error("Run this checker with an installed AtomLoom Python SDK.")
    with TemporaryDirectory(prefix="atomloom-pcm16-checkpoint-") as scratch:
        run_witness(args.cli.resolve(strict=True), args.example.resolve(strict=True), Path(scratch))


if __name__ == "__main__":
    main()
