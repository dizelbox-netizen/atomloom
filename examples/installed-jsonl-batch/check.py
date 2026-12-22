"""Run two synthetic export reconciliations through native file batch publication."""
import argparse
import importlib.metadata
import json
from pathlib import Path
import stat
import subprocess
import sys
import tempfile

from atomloom.jsonl_stream import read_jsonl_frames

SOURCE = Path(__file__).resolve().parents[1] / "normalized-source-reconcile"
PLAN = "f1902219b6b3536765a720b1af9a595ea843b1cf97841b4683ea3149fb6413d1"
LEAF = "reconciliation.jsonl"
LIMIT = 2
PUBLIC_ERROR = {"invalid_input", "conflict", "limit", "source_unavailable", "policy_denied",
                "invalid_version", "canceled", "failed"}


def publish(cli, input_file, directory, *, plan=PLAN):
    """An owner opened the regular file and chose this private directory and fixed leaf."""
    import os
    if not stat.S_ISREG(os.fstat(input_file.fileno()).st_mode):
        raise ValueError("expected a caller-opened regular file")
    args = [cli, "run-jsonl-file", SOURCE / "flow.loom.json", "--expect-plan", plan,
            "--max-records", str(LIMIT), "--directory", directory, "--name", LEAF,
            "--max-output-bytes", "8192"]
    try:
        result = subprocess.run(args, stdin=input_file, stdout=subprocess.DEVNULL,
                                stderr=subprocess.PIPE, timeout=15)
    except subprocess.TimeoutExpired:
        raise RuntimeError("commit uncertain; inspect the expected destination, do not retry") from None
    if len(result.stderr) > 4096:
        return "invalid_engine_response"
    if result.returncode == 0:
        return "ok" if not result.stderr else "invalid_engine_response"
    if result.returncode != 1:
        return "invalid_engine_response"
    try:
        code = json.loads(result.stderr)["code"]
    except (ValueError, TypeError, KeyError):
        return "invalid_engine_response"
    return code if isinstance(code, str) and code in PUBLIC_ERROR else "invalid_engine_response"


def row(value):
    return json.dumps(value, separators=(",", ":"), ensure_ascii=False).encode("utf-8") + b"\n"


def check(cli):
    # Two distinct documented snapshots: the maintained fixture, then a
    # hand-authored recognition event at the signed int64 minimum.
    baseline = json.loads((SOURCE / "input.json").read_bytes())
    boundary = -(1 << 63)
    second = {**baseline, "before": [{"id": boundary, "state_code": "OPEN"}],
              "after": [{"id": boundary, "display_state": 9}]}
    goldens = (json.loads((SOURCE / "expected.json").read_bytes()), {
        "before_provenance": [{"id": boundary, "status": "active", "status_from": "state_code"}],
        "after_provenance": [{"id": boundary, "status": "closed_confirmed", "status_from": "display_state"}],
        "observed_diff": [{"id": boundary, "before": {"id": boundary, "status": "active"},
                           "after": {"id": boundary, "status": "closed_confirmed"}}],
    })
    with tempfile.TemporaryDirectory(prefix="atomloom-jsonl-host-") as work:
        root = Path(work)
        target = root / "reviewed output"
        target.mkdir(mode=0o700)
        good, bad = root / "records.jsonl", root / "bad.jsonl"
        with good.open("xb") as fp:
            fp.write(row(baseline))
            fp.write(row(second))
        with bad.open("xb") as fp:
            fp.write(row(baseline))
            fp.write(b'{"marker":"private-fixture-marker"\n')
            fp.write(row(second))
        with bad.open("rb") as fp:
            assert publish(cli, fp, target) == "invalid_input" and not fp.closed
        assert not list(target.iterdir())
        with good.open("rb") as fp:
            assert publish(cli, fp, target, plan="0" * 64) == "conflict" and not fp.closed
        assert not list(target.iterdir())
        with good.open("rb") as fp:
            assert publish(cli, fp, target) == "ok" and not fp.closed

        output = target / LEAF
        def verify():
            with output.open("rb") as fp:
                stream = read_jsonl_frames(fp, max_records=LIMIT)
                for i, want in enumerate(goldens):
                    assert next(stream) == {"index": i, "outputs": want}
                    assert not stream.complete
                assert next(stream, None) is None and stream.complete and not fp.closed
        verify()
        before = output.stat()
        with bad.open("rb") as fp:
            assert publish(cli, fp, target) == "conflict" and not fp.closed
        assert list(target.iterdir()) == [output]
        after = output.stat()
        assert (before.st_ino, before.st_size, before.st_mtime_ns) == (after.st_ino, after.st_size, after.st_mtime_ns)
        verify()
    return {"status": "passed", "records": LIMIT, "exact_signed_ids": True, "no_overwrite": True}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("cli", type=Path, help="trusted stock AtomLoom executable")
    args = parser.parse_args()
    if not sys.platform.startswith(("darwin", "linux", "freebsd")):
        parser.exit(2, "This fixture is supported on POSIX macOS/Linux/FreeBSD.\n")
    importlib.metadata.distribution("atomloom")
    print(json.dumps(check(args.cli.resolve(strict=True)), separators=(",", ":")))
