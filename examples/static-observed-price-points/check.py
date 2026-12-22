"""Check exact visual geometry and both ordinary CLI formats."""
import json
from pathlib import Path
import subprocess
import sys
import xml.etree.ElementTree as ET

ROOT = Path(__file__).resolve().parent
CLI = Path(sys.argv[1]).resolve()
FLOW = ROOT / "flow.loom"
DOC = ROOT / "flow.loom.json"
SAMPLE = ROOT / "input.json"
NS = {"m": "http://www.w3.org/2000/svg"}


def run(*args):
    result = subprocess.run([CLI, *args], capture_output=True, timeout=10, check=False)
    assert result.returncode == 0 and not result.stderr, result
    return result.stdout


assert run("compile-text", FLOW) == DOC.read_bytes()
actual = run("run-text", FLOW, "--input", SAMPLE)
assert actual == run("run", DOC, "--input", SAMPLE)
xml = json.loads(actual)["svg"]
tree = ET.fromstring(xml)
markers = tree.findall(".//m:circle", NS)
assert [(m.get("cx"), m.get("cy")) for m in markers] == [
    ("150", "68"), ("172", "258"), ("608", "258")
]
assert ["3600001" in m.findtext("m:title", namespaces=NS) for m in markers] == [True, False, False]
assert [m.findtext("m:title", namespaces=NS).rsplit(": ", 1)[-1] for m in markers] == [
    "3600001", "3580001", "3580001",
]
axis = tree.findall(".//m:line", NS)
assert len(axis) == 2
assert all(a.get("x1") == a.get("x2") or a.get("y1") == a.get("y2") for a in axis)
assert not tree.findall(".//m:polyline", NS)
assert not tree.findall(".//m:script", NS)
assert "no values are inferred" in tree.findtext("m:desc", namespaces=NS)
print("Observed price points: actual irregular spacing, exact value labels, two axes, and text/JSON parity.")
