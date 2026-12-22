"""Check the independent typed chart geometry before any renderer consumes it."""
from fractions import Fraction
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
import xml.etree.ElementTree as ET

HERE = Path(__file__).resolve().parent
NS = "{http://www.w3.org/2000/svg}"
FIXTURE_SVG = "8e55f7499be13a38ea9e886ed641be01d9946fa6bd0d148c37a343aa987fcb6f"
ROWS = [("Поступление", 9223372036854775807), ("Убытие", -9223372036854775808),
        ("Без изменений", 0), ("<блок> & запас", 4611686018427387904)]


def check(cli, work):
    p = HERE / "input.json"
    def call(*args, reject=False):
        r = subprocess.run([cli, *args], capture_output=True, timeout=10)
        if reject:
            if r.returncode != 1 or r.stdout or json.loads(r.stderr)["code"] != "invalid_input":
                raise SystemExit("Expected equal refusal with no DTO/SVG")
        elif r.returncode or r.stderr:
            raise SystemExit("Unexpected native chart failure")
        return r.stdout
    svg = json.loads(call("run-text", HERE / "flow.loom", "--input", p))["svg"]
    if sha256(svg.encode("utf-8")).hexdigest() != FIXTURE_SVG:
        raise SystemExit("Old stock SVG bytes changed")
    low, high = min(n for _, n in ROWS), max(n for _, n in ROWS)
    pos = lambda v: 216 + int(Fraction((v - low) * 264, high - low))
    axis = pos(0)
    expected = [{"label": label, "decimal_value": str(value),
                 "sign": "negative" if value < 0 else "positive" if value > 0 else "zero",
                 "x": min(pos(value), axis), "width": abs(pos(value) - axis), "y": 56 + 32 * i}
                for i, (label, value) in enumerate(ROWS)]
    layout = HERE / "layout.loom"
    raw = call("run-text", layout, "--input", p)
    if json.loads(raw) != {"rows": 4, "layout": {
            "width": 640, "height": 200, "axis_x": axis, "title": "Изменение запасов", "rows": expected,
    }}:
        raise SystemExit("Exact typed chart geometry differs")
    rects = [r for r in ET.fromstring(svg).iter(NS + "rect") if r.get("height") == "12"]
    if [{field: int(r.get(field)) for field in ("x", "y", "width")} for r in rects] != [
            {field: row[field] for field in ("x", "y", "width")} for row in expected]:
        raise SystemExit("Old SVG and typed geometry differ")
    portable = work / "portable.json"
    portable.write_bytes(call("compile-text", layout))
    if call("run", portable, "--input", p) != raw:
        raise SystemExit("Typed geometry portable parity differs")
    bad = work / "bad.json"
    fixture = json.loads(p.read_bytes())["text"]
    bad.write_text(json.dumps({"text": fixture + "unsupported\u202e,8\n"}))
    for source in ("flow.loom", "layout.loom"):
        call("run-text", HERE / source, "--input", bad, reject=True)


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: check-layout.py /absolute/path/to/atomloom")
    with TemporaryDirectory(prefix="atomloom-bar-layout-") as work:
        check(Path(sys.argv[1]).resolve(strict=True), Path(work))
    print("Typed bar layout: exact closed signed geometry and identical prior SVG bytes.")
