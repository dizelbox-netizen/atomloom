"""Check text/portable output against the independent synthetic report oracle."""
from hashlib import sha256
import json
from pathlib import Path
import runpy
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
PINS = {
    "flow.loom": "6d9587ac5179da0281a0df61df8b7130e56031f42b429d29ad1c835abb6d2fc4",
    "input.json": "ab92e771aa73505b612d97e0eb58d6566b8b61d4d17be78fe6d3e3427b5565bc",
    "expected.json": "bbf82dd6e65a5dbde1ff33733cc2017fe2706ab3b3515f52572964415bd013ec",
    "oracle.py": "2f91233ffcdf8355fa781aff60919a2428fa437e439e5ffb4bf0a213b0cf191e",
    "workspace.json": "33b131835807b6c70ca991aa0efd256baea21259927d14401201747e961597a6",
    "overflow.json": "db61c7f47717ae3b62b4213d5b048ba0f08f7b31315b590f616d4ec5de9b79c9",
}


def decode(raw):
    def closed(pairs):
        obj = dict(pairs)
        assert len(pairs) == len(obj), "duplicate JSON member"
        return obj
    return json.loads(raw, object_pairs_hook=closed)


def verify(binary, scratch):
    exact = {}
    for name, digest in PINS.items():
        exact[name] = (HERE / name).read_bytes()
        assert sha256(exact[name]).hexdigest() == digest, name
    assert decode(exact["workspace.json"]) == dict(
        format="atomloom.studio.workspace", version=1,
        formula=exact["flow.loom"].decode("utf-8"), inputs=exact["input.json"].decode("utf-8"),
    )
    oracle = runpy.run_path(str(HERE / "oracle.py"))["independent_report"]
    sample = decode(exact["input.json"])
    assert oracle(sample) == decode(exact["expected.json"])

    flow = HERE / "flow.loom"
    portable, input_path = scratch / "portable.json", scratch / "input.json"

    def cli(*args, denied=False):
        process = subprocess.run([binary, *args], cwd=scratch, stdin=subprocess.DEVNULL,
                                 capture_output=True, timeout=15)
        if denied:
            assert process.returncode == 1 and not process.stdout, "refusal must have no result"
        else:
            assert process.returncode == 0 and not process.stderr, "offline native check failed"
        return process.stdout

    portable.write_bytes(cli("compile-text", flow))

    def execute(value, denied=False):
        input_path.write_text(json.dumps(value), encoding="utf-8")
        authored = cli("run-text", flow, "--input", input_path, denied=denied)
        typed = cli("run", portable, "--input", input_path, denied=denied)
        assert authored == typed, "text/portable bytes differ"
        if not denied:
            actual = decode(authored)
            assert actual == oracle(value), "fragment or ordered group values differ"
            return actual
        return None

    result = execute(sample)
    assert result == decode(exact["expected.json"])
    assert result["by_window"][1] == dict(window_key=[0], contributed_ticks=9, fragment_count=2)
    reverse = execute(dict(sample, rows=list(reversed(sample["rows"]))))
    assert [r["source_key"] for r in reverse["by_source"]] == [["B"], ["A"]]
    assert [r["window_key"] for r in reverse["by_window"]] == [[0], [5], [-5]]
    assert execute(dict(sample, rows=[])) == dict(fragments=[], by_source=[], by_window=[])

    overflow = decode(exact["overflow.json"])
    try:
        oracle(overflow)
    except OverflowError:
        pass
    else:
        raise AssertionError("independent oracle should detect overflowing contributions")
    execute(overflow, denied=True)
    rows = sample["rows"]
    execute(dict(sample, rows=[rows[0], dict(rows[1], end=False)]), denied=True)


if __name__ == "__main__":
    if len(sys.argv) != 2 or not Path(sys.argv[1]).is_absolute():
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    with TemporaryDirectory(prefix="atomloom-interval-contributions-") as folder:
        verify(Path(sys.argv[1]), Path(folder))
    print("Interval contributions: exact text/portable parity and no-output refusals.")
