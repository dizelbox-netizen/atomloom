"""Exercise the exact relationship map in both native formula formats."""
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
sheetns = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
relns = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
pkgns = "http://schemas.openxmlformats.org/package/2006/relationships"
workbook = f'''<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<workbook xmlns="{sheetns}" xmlns:r="{relns}"><sheets>
 <sheet name="Другой лист" sheetId="7" r:id="rId2"/>
 <sheet name="Сверка" sheetId="2" r:id="rId9"/>
</sheets></workbook>'''
relationships = f'''<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="{pkgns}">
 <Relationship Id="rId9" Type="{relns}/worksheet" Target="worksheets/sheet19.xml"/>
 <Relationship Id="rId2" Type="{relns}/worksheet" Target="worksheets/sheet1.xml"/>
</Relationships>'''
member = "xl/worksheets/sheet19.xml"
sheet = f'''<worksheet xmlns="{sheetns}"><sheetData><row r="2">
 <c r="A2" t="inlineStr"><is><t>0009007199254740993</t></is></c>
 <c r="C2" t="b"><v>0</v></c>
 <c r="D2" t="inlineStr"><is><t/></is></c>
 <c r="F2"><v>1500000</v></c>
</row></sheetData></worksheet>'''
unselected = f'''<worksheet xmlns="{sheetns}"><sheetData><row r="1">
 <c r="A1" t="inlineStr"><is><t>НЕ ТОТ ЛИСТ</t></is></c>
</row></sheetData></worksheet>'''
expected = {"member": member, "cells": [
    {"address": "A2", "row": 2, "column": 1, "kind": "string", "value": "0009007199254740993"},
    {"address": "C2", "row": 2, "column": 3, "kind": "bool", "value": False},
    {"address": "D2", "row": 2, "column": 4, "kind": "string", "value": ""},
    {"address": "F2", "row": 2, "column": 6, "kind": "int64", "value": 1500000},
]}


def make_archive(book=workbook, rels=relationships):
    buffer = io.BytesIO()
    with zipfile.ZipFile(buffer, "w", compression=zipfile.ZIP_DEFLATED) as archive:
        archive.writestr("xl/workbook.xml", book.encode("utf-8"))
        archive.writestr("xl/_rels/workbook.xml.rels", rels.encode("utf-8"))
        archive.writestr("xl/worksheets/sheet1.xml", unselected.encode("utf-8"))
        archive.writestr("xl/worksheets/sheet2.xml", unselected.encode("utf-8"))
        archive.writestr(member, sheet.encode("utf-8"))
    return base64.b64encode(buffer.getvalue()).decode("ascii")


with tempfile.TemporaryDirectory(prefix="atomloom-named-worksheet-") as work:
    root = Path(work)
    source, portable, inputs = here / "flow.loom", root / "flow.json", root / "input.json"
    portable.write_bytes(subprocess.check_output([binary, "compile-text", source], timeout=15))
    commands = ([binary, "run-text", source, "--input", inputs],
                [binary, "run", portable, "--input", inputs])

    def check(data, name, want=None):
        inputs.write_text(json.dumps({"archive_base64": data, "sheet_name": name}), encoding="utf-8")
        got = [subprocess.run(cmd, capture_output=True, timeout=15) for cmd in commands]
        if want is None:
            assert all(run.returncode == 1 and not run.stdout for run in got), got
            assert all(json.loads(run.stderr)["node"] == "member" for run in got), got
        else:
            assert all(run.returncode == 0 and not run.stderr for run in got), got
            assert got[0].stdout == got[1].stdout and json.loads(got[0].stdout) == want, got

    check(make_archive(), "Сверка", expected)
    check(make_archive(), "сверка")
    check(make_archive(book=workbook.replace('name="Другой лист"', 'name="Сверка"')), "Сверка")
    check(make_archive(rels=relationships.replace('Target="worksheets/sheet19.xml"',
        'TargetMode="External" Target="https://example.invalid/sheet19.xml"')), "Сверка")
    check(make_archive(rels=relationships.replace("worksheets/sheet19.xml", "worksheets/../sheet19.xml")), "Сверка")

print("Selected worksheet: exact relationship, not ordinal guess; leading-zero ID/empty/absent preserved.")
