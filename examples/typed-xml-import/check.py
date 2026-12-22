"""Check a handwritten XML snapshot and the pure native import/export inverse."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

here = Path(__file__).resolve().parent
binary = Path(sys.argv[1]).resolve(strict=True)
good = (here / "input.xml").read_text(encoding="utf-8")
rows = [{"id": -(1 << 63), "active": False, "label": " Север & <б>\r\n "},
        {"id": (1 << 63) - 1, "active": True, "label": ""}]
with tempfile.TemporaryDirectory(prefix="atomloom-typed-xml-") as work:
    root = Path(work)
    source = here / "flow.loom"
    doc = subprocess.check_output([binary, "compile-text", source], timeout=15)
    portable = root / "flow.json"
    portable.write_bytes(doc)
    inp = root / "input.json"
    inp.write_text(json.dumps({"text": good}), encoding="utf-8")
    one = subprocess.check_output([binary, "run-text", source, "--input", inp], timeout=15)
    two = subprocess.check_output([binary, "run", portable, "--input", inp], timeout=15)
    got = json.loads(one)
    assert one == two and got == {"imported": rows, "reopened": rows}
    assert all(type(r["id"]) is int and type(r["active"]) is bool for r in got["imported"])
    old = "<id>9223372036854775807</id><active>true</active>"
    changed = good.replace(old, "<active>true</active><id>9223372036854775807</id>", 1)
    assert changed != good
    inp.write_text(json.dumps({"text": changed}), encoding="utf-8")
    invalid = subprocess.run([binary, "run", portable, "--input", inp], capture_output=True, timeout=15)
    assert invalid.returncode == 1 and not invalid.stdout and json.loads(invalid.stderr)["code"] == "invalid_input"
print("Typed XML import: handwritten exact signed rows, stock export/import roundtrip, and wrong order rejected.")
