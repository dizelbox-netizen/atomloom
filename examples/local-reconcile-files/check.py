"""Verify the standalone recipe against a trusted, freshly built native CLI."""
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
PROFILE = "9d0a474bbaaaf269bef8c1f6a41bbe87264767a6fbe87d34072da327cefcfdd0"
PLAN = "f1902219b6b3536765a720b1af9a595ea843b1cf97841b4683ea3149fb6413d1"
binary = Path(sys.argv[1]).resolve(strict=True)
expected = json.loads((HERE / "expected.json").read_bytes())

with TemporaryDirectory(prefix="atomloom-export-proof-") as temp:
    tmp = Path(temp)
    outdir = tmp / "out"
    outdir.mkdir()
    output = outdir / "changes.jsonl"

    def invoke(*, before=HERE / "before.json", after=HERE / "after.json",
               profile_pin=PROFILE, plan=PLAN, name=output.name, error=None):
        result = subprocess.run([
            sys.executable, "-I", "-B", HERE / "run.py", "--atomloom", binary,
            "--before", before, "--after", after, "--profile", HERE / "profile.json",
            "--expect-profile", profile_pin, "--expect-plan", plan,
            "--directory", outdir, "--name", name,
        ], capture_output=True, timeout=12)
        assert result.stdout == b""
        if error is None:
            assert result.returncode == 0 and result.stderr == b"", result.stderr
        else:
            assert result.returncode == 1 and result.stderr == (error + "\n").encode(), result.stderr

    invoke(profile_pin="0"*64, before=tmp / "nonexistent-private-input", error="conflict")
    invoke(plan="0"*64, error="conflict")
    broken = tmp / "nonexistent-private-input"
    for raw, error in (
        (b'[{"id":1,"id":2}]', "invalid_input"),
        (b'[{"id":1.0}]', "invalid_input"),
        (b'[{"id":9223372036854775808}]', "invalid_input"),
        (b'[{"id":1,"state_code":"UNLISTED"}]', "invalid_input"),
        (b" " * ((64 << 10) + 1), "limit"),
    ):
        broken.write_bytes(raw)
        invoke(before=broken, error=error)
        assert not list(outdir.iterdir())
    invoke(name="../escape.jsonl", error="invalid_input")
    assert not (tmp / "escape.jsonl").exists()
    assert not list(outdir.iterdir())

    invoke()
    original = output.read_bytes()
    assert [json.loads(line) for line in original.splitlines()] == [
        {"type": "record", "index": 0, "outputs": expected}, {"type": "complete", "records": 1},
    ]
    assert expected["observed_diff"][1]["id"] == (1 << 63)-1
    assert expected["observed_diff"][2]["after"] is None
    invoke(error="conflict")
    assert output.read_bytes() == original and list(outdir.iterdir()) == [output]
print("Local file reconciliation: exact MaxInt64, provenance, unobserved ID and no-clobber verified.")
