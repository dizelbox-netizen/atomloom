import base64
import json
from pathlib import Path
import struct
import subprocess
import sys
import tempfile

root = Path(__file__).resolve().parent
cli, fixture = (Path(x).resolve(strict=True) for x in sys.argv[1:])
sample = json.loads(fixture.read_bytes())
source = base64.b64decode(sample["jpeg_bytes"], validate=True)


def run(*args):
    return subprocess.run([cli, *args], capture_output=True, check=True, timeout=15).stdout


def geometry(png, color_type):
    raw = base64.b64decode(png, validate=True)
    assert raw.startswith(b"\x89PNG\r\n\x1a\n")
    if color_type is not None:
        assert raw[24:26] == bytes((8, color_type))
    return struct.unpack(">II", raw[16:24])


with tempfile.TemporaryDirectory(prefix="atomloom-display-crop-") as d:
    d = Path(d)
    inp, portable = d / "input.json", d / "flow.json"
    inp.write_text(json.dumps({"data": sample["jpeg_bytes"], "left": 2, "top": 3, "width": 4, "height": 6}))
    authored = run("run-text", root / "flow.loom", "--input", inp)
    portable.write_bytes(run("compile-text", root / "flow.loom"))
    assert run("run", portable, "--input", inp) == authored
    result = json.loads(authored)
    assert set(result) == {"display_png", "crop_png"}
    assert geometry(result["display_png"], 2) == (10, 18)
    assert geometry(result["crop_png"], None) == (4, 6)
    inp.write_text(json.dumps({"data": base64.b64encode(source + b"x").decode(), "left": 2, "top": 3, "width": 4, "height": 6}))
    p = subprocess.run([cli, "run-text", root / "flow.loom", "--input", inp],
                       capture_output=True, timeout=15, check=False)
    assert p.returncode and not p.stdout and json.loads(p.stderr)["code"] == "invalid_input"
print("EXIF 6: full 10x18 PNG, explicit 4x6 crop in display coordinates, exact text/portable parity")
