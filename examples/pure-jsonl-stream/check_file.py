"""Check actual root-anchored JSONL file publication via a native CLI."""
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
BIN = Path(sys.argv[1]).resolve(strict=True)
PIN = "928b18892e7829dd5adb16e88492e62bc9c0057d4f8e8d4054dae5c3967401ad"
INPUT = (HERE / "input.jsonl").read_bytes()
EXPECTED = (HERE / "expected.jsonl").read_bytes()

with TemporaryDirectory(prefix="atomloom-jsonl-new-file-") as folder:
    directory = Path(folder)

    def run(payload, *, leaf="out.jsonl", pin=PIN, cap="4096", code=None):
        args = [BIN, "run-jsonl-file", HERE/"flow.loom.json", "--expect-plan", pin,
                "--max-records", "2", "--directory", directory, "--name", leaf,
                "--max-output-bytes", cap]
        p = subprocess.run(args, input=payload, capture_output=True, timeout=20)
        assert not p.stdout
        if code:
            assert p.returncode and json.loads(p.stderr)["code"] == code and b"private-test" not in p.stderr
        else:
            assert not p.returncode and not p.stderr

    run(b'{"n":1}\n{"private-test":true}', code="invalid_input")
    run(INPUT, cap="10", code="limit")
    run(INPUT, leaf="../outside", code="invalid_input")
    run(b"not JSON", pin="0"*64, code="conflict")
    assert not list(directory.iterdir())
    run(INPUT)
    result = directory / "out.jsonl"
    assert result.read_bytes() == EXPECTED
    run(b"not JSON", code="conflict")
    target = directory / "link.jsonl"
    target.symlink_to(result.name)
    run(b"not JSON", leaf=target.name, code="conflict")
    assert {f.name for f in directory.iterdir()} == {result.name, target.name}
    assert result.read_bytes() == EXPECTED and target.is_symlink()
print("Native JSONL new file: exact complete output; stale, malformed, capped and existing paths left untouched.")
