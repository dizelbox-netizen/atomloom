"""Read independently authored typed XML fixture with a stock CLI and ElementTree."""
import json
from pathlib import Path
import subprocess
import sys
from xml.etree import ElementTree

here = Path(__file__).resolve().parent
binary = Path(sys.argv[1]).resolve(strict=True)
text, portable, payload = (here / name for name in ("flow.loom", "flow.loom.json", "input.json"))
assert subprocess.check_output([binary,"compile-text",text],timeout=12) == portable.read_bytes()
first = subprocess.check_output([binary,"run-text",text,"--input",payload],timeout=12)
assert first == subprocess.check_output([binary,"run",portable,"--input",payload],timeout=12)
decoded = json.loads(first)
assert decoded == json.loads((here/"expected.json").read_bytes())
root = ElementTree.fromstring(decoded["xml"])
assert root.tag == "observations" and not root.attrib and root.text is None
assert [child.tag for child in root] == ["sample","sample"]
records = []
for child in root:
    assert not child.attrib and child.text is None and child.tail is None
    assert [field.tag for field in child] == ["label","value","ready"]
    assert all(not field.attrib and len(field)==0 and field.tail is None for field in child)
    records.append({"label":child[0].text or "", "value":int(child[1].text), "ready":child[2].text=="true"})
assert records == json.loads(payload.read_bytes())["rows"]
print("Typed XML export: native/portable parity and independent exact XML readback verified.")
