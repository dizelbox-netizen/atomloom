"""Exact native text/portable test against exhaustive simple-path enumeration."""
from hashlib import sha256
import json
from pathlib import Path
import runpy
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
PINS = {
    "flow.loom": "7ce73f4df95d815342d8b5a46f2d9f1d007897ce0ceb59cf4fe1c4136d14f2e8",
    "oracle.py": "9b562ce87d658ef316fef8a2dac4da630cb3d211a43d7b2f50cf0d0688052b1c",
    "oracle.jsonl": "cf9671d31eec807e3b16c058ed053090d86fdc7255c5187aa2d2655059107664",
    "input.json": "72bea513446b89cf5b7ad69ee985ac84d7a9540c21b18d8e16458c03c79817d5",
    "workspace.json": "dbff19ef30dd508cb218b30359a9450891c6ad81df26eb77cd2fd88e6d04d66e"
}


def verify(binary, scratch):
    for name, digest in PINS.items():
        assert sha256((HERE / name).read_bytes()).hexdigest() == digest, name
    flow, sample = HERE / "flow.loom", HERE / "input.json"
    assert json.loads((HERE / "workspace.json").read_bytes()) == dict(
        format="atomloom.studio.workspace", version=1, formula=flow.read_bytes().decode(),
        inputs=sample.read_bytes().decode(),
    )
    oracle = runpy.run_path(str(HERE / "oracle.py"))["oracle"]
    cases = [json.loads(line) for line in (HERE / "oracle.jsonl").read_text().splitlines()]
    assert len(cases) == 6 and json.loads(sample.read_bytes()) == cases[-1]["input"]
    assert cases[-1]["expected"] == dict(found=True, path=["s","A","z","t"], hops=3)
    portable, inputs = scratch / "portable.json", scratch / "input.json"

    def cli(*args, denied=False):
        proc = subprocess.run([binary, *args], cwd=scratch, stdin=subprocess.DEVNULL,
                              capture_output=True, timeout=15)
        if denied:
            assert proc.returncode == 1 and not proc.stdout, "refusal must have no output"
        else:
            assert proc.returncode == 0 and not proc.stderr, "native CLI check failed"
        return proc.stdout

    portable.write_bytes(cli("compile-text", flow))

    def run(data, denied=False):
        inputs.write_text(json.dumps(data), encoding="utf-8")
        text = cli("run-text", flow, "--input", inputs, denied=denied)
        typed = cli("run", portable, "--input", inputs, denied=denied)
        assert text == typed
        if not denied:
            return json.loads(text)

    for c in cases:
        assert oracle(**c["input"]) == c["expected"]
        assert run(c["input"]) == {"witness": c["expected"]}
    data = cases[-1]["input"]
    identity = dict(data, target=data["start"])
    for invalid in (
        dict(data, target="unknown"),
        dict(identity, edges=data["edges"]+[{"from":"z","to":"unknown"}]),
        dict(data, edges=data["edges"]+[data["edges"][0]]),
        dict(data, nodes=data["nodes"]+[data["nodes"][0]]),
        dict(identity, nodes=[dict(data["nodes"][0],duration=True),*data["nodes"][1:]]),
    ):
        run(invalid, denied=True)


if __name__ == "__main__":
    if len(sys.argv) != 2 or not Path(sys.argv[1]).is_absolute():
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    with TemporaryDirectory(prefix="atomloom-graph-shortest-path-") as folder:
        verify(Path(sys.argv[1]), Path(folder))
    print("Fewest-hop graph path: six exact text/portable cases and five no-output refusals.")
