"""Create an independent ZIP and exercise both native formula formats."""

import base64
import io
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import zipfile

here = Path(__file__).resolve().parent
binary = Path(sys.argv[1]).resolve(strict=True)
source = here / "flow.loom"
part = "xl/worksheets/sheet3.xml"
ns = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
worksheet = f"""<worksheet xmlns="{ns}">
 <sheetData>
  <row r="2"><c r="A2"><v>-9223372036854775808</v></c><c r="C2" t="inlineStr"><is><t xml:space="preserve"> Киров 🚦 &amp; &#13;
 </t></is></c><c r="AA2" t="b"><v>0</v></c></row>
  <row r="9"><c r="B9" t="inlineStr"><is><t></t></is></c></row>
  <row r="1048576"><c r="XFD1048576" t="n"><v>9223372036854775807</v></c></row>
 </sheetData>
</worksheet>"""
formula_member = worksheet.replace("<v>0</v>", "<f>1+1</f><v>0</v>")
assert formula_member != worksheet
buffer = io.BytesIO()
with zipfile.ZipFile(buffer, "w", compression=zipfile.ZIP_DEFLATED) as archive:
    archive.writestr("xl/worksheets/sheet1.xml", "not a worksheet")
    archive.writestr(part, worksheet.encode("utf-8"))
    archive.writestr("xl/worksheets/sheet4.xml", formula_member.encode("utf-8"))
raw = buffer.getvalue()
with zipfile.ZipFile(io.BytesIO(raw)) as archive:
    assert archive.testzip() is None and archive.read(part) == worksheet.encode("utf-8")
encoded = base64.b64encode(raw).decode("ascii")
expected = {"cells": [
    {"row": 2, "column": 1, "address": "A2", "kind": "int64", "value": -9223372036854775808},
    {"row": 2, "column": 3, "address": "C2", "kind": "string", "value": " Киров 🚦 & \r\n "},
    {"row": 2, "column": 27, "address": "AA2", "kind": "bool", "value": False},
    {"row": 9, "column": 2, "address": "B9", "kind": "string", "value": ""},
    {"row": 1048576, "column": 16384, "address": "XFD1048576", "kind": "int64", "value": 9223372036854775807},
]}

with tempfile.TemporaryDirectory(prefix="atomloom-sparse-worksheet-") as directory:
    tmp = Path(directory)
    input_file = tmp / "input.json"
    portable = tmp / "flow.json"
    portable.write_bytes(subprocess.check_output([binary, "compile-text", source], timeout=15))

    def select(name):
        input_file.write_text(json.dumps({"archive_base64": encoded, "worksheet_member": name}),
                              encoding="utf-8")

    native_cmd = [binary, "run-text", source, "--input", input_file]
    portable_cmd = [binary, "run", portable, "--input", input_file]
    select(part)
    native = subprocess.check_output(native_cmd, timeout=15)
    assert native == subprocess.check_output(portable_cmd, timeout=15)
    actual = json.loads(native)
    assert actual == expected, actual
    assert [type(cell["value"]) for cell in actual["cells"]] == [int, str, bool, str, int]
    for bad in ("xl/worksheets/missing.xml", "xl/worksheets/sheet1.xml", "xl/worksheets/sheet4.xml"):
        select(bad)
        for command in (native_cmd, portable_cmd):
            result = subprocess.run(command, capture_output=True, timeout=15)
            assert result.returncode == 1 and not result.stdout, result
            assert json.loads(result.stderr)["code"], result.stderr

print("Explicit ZIP worksheet: 5 exact sparse typed cells; no default selection, formula evaluation or partial output.")
