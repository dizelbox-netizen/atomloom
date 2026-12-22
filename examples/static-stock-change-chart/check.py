"""Independent exact scales and inert XML structure for stock signed charts."""
from fractions import Fraction
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
import xml.etree.ElementTree as ET

HERE = Path(__file__).resolve().parent
NS = "{http://www.w3.org/2000/svg}"
VALUES = [("Поступление", (1 << 63) - 1), ("Убытие", -(1 << 63)),
          ("Без изменений", 0), ("<блок> & запас", 1 << 62)]
LIMITS = {"svg", "title", "rect", "g", "text", "line"}


def native(cli, *args, error=None):
    r = subprocess.run([cli, *args], capture_output=True, timeout=10)
    if error:
        if r.returncode != 1 or r.stdout or json.loads(r.stderr)["code"] != error:
            raise SystemExit("Expected stock refusal without chart")
    elif r.returncode or r.stderr:
        raise SystemExit("Unexpected stock chart failure")
    return r.stdout


def run(cli, source):
    return native(cli, "run-text", HERE / "flow.loom", "--input", source)


def check(cli, work):
    path = HERE / "input.json"
    source = run(cli, path)
    out = json.loads(source)
    if out["rows"] != len(VALUES):
        raise SystemExit("Unexpected chart row count")
    root = ET.fromstring(out["svg"])
    if root.tag != NS + "svg" or root.get("viewBox") != "0 0 640 200":
        raise SystemExit("Unexpected SVG extent")
    allowed_attributes = {"width", "height", "viewBox", "role", "fill", "x", "y", "x1", "y1",
                          "x2", "y2", "stroke", "font-family", "font-size", "text-anchor"}
    for node in root.iter():
        if node.tag not in {NS + tag for tag in LIMITS} or not node.attrib.keys() <= allowed_attributes:
            raise SystemExit("Unexpected markup or attribute, not a static report")
    group = root.find(NS + "g")
    title = "Изменение запасов"
    if root.findtext(NS + "title") != title or group.findtext(NS + "text") != title:
        raise SystemExit("Expected static title")
    low, high = min(n for _, n in VALUES), max(n for _, n in VALUES)
    coordinate = lambda n: 216 + int(Fraction((n - low) * 264, high - low))
    axis = coordinate(0)
    if int(group.find(NS + "line").get("x1")) != axis:
        raise SystemExit("Incorrect signed zero axis")
    rows = group.findall(NS + "g")
    if len(rows) != len(VALUES):
        raise SystemExit("Unexpected chart order or row count")
    for elem, (label, amount) in zip(rows, VALUES):
        text = [node.text for node in elem.findall(NS + "text")]
        rect = elem.find(NS + "rect")
        endpoint = coordinate(amount)
        if text != [label, str(amount)] or int(rect.get("x")) != min(endpoint, axis)                 or int(rect.get("width")) != abs(endpoint - axis):
            raise SystemExit("Independent exact signed coordinate oracle differs")
    compiled = work / "flow.json"
    compiled.write_bytes(native(cli, "compile-text", HERE / "flow.loom"))
    if native(cli, "run", compiled, "--input", path) != source or run(cli, path) != source:
        raise SystemExit("Text/portable/repeated bytes differ")
    fixture = json.loads(path.read_bytes())["text"]
    path = work / "alternate.json"
    for tail in ("beyond,9223372036854775808\n", "unsafe\u202e,7\n", "missing,\n"):
        path.write_text(json.dumps({"text": fixture + tail}))
        native(cli, "run-text", HERE / "flow.loom", "--input", path, error="invalid_input")


if __name__ == "__main__":
    if not (len(sys.argv) == 2 or len(sys.argv) == 4 and sys.argv[2] == "--export"):
        raise SystemExit("usage: check.py CLI [--export INPUT]")
    tool = Path(sys.argv[1]).resolve(strict=True)
    if len(sys.argv) == 4:
        sys.stdout.buffer.write(json.loads(run(tool, Path(sys.argv[3]).resolve(strict=True)))["svg"].encode("utf-8"))
    else:
        with TemporaryDirectory(prefix="atomloom-svg-chart-") as tmp:
            check(tool, Path(tmp))
        print("Static SVG: exact int64 labels and scaling, inert XML and portable equality.")
