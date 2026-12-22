"""Verify sparse worksheet and telemetry compositions through the native CLI."""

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
ns = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
part = "xl/worksheets/sheet6.xml"
sheet = f"""<m:worksheet xmlns:m="{ns}"><m:sheetData>
 <m:row r="2">
  <m:c r="A2"><m:v>-9223372036854775808</m:v></m:c>
  <m:c r="C2" t="inlineStr"><m:is><m:t>Север 🚦</m:t></m:is></m:c>
  <m:c r="AA2" t="b"><m:v>0</m:v></m:c>
 </m:row>
 <m:row r="9"><m:c r="B9" t="inlineStr"><m:is><m:t/></m:is></m:c></m:row>
</m:sheetData></m:worksheet>"""
buffer = io.BytesIO()
with zipfile.ZipFile(buffer, "w", compression=zipfile.ZIP_DEFLATED) as archive:
    archive.writestr(part, sheet.encode("utf-8"))
compressed = base64.b64encode(buffer.getvalue()).decode("ascii")


def mapping(src, name, kind, nullable=False):
    return {"from": src, "name": name, "kind": kind, "nullable": nullable}


worksheet = {
    "archive_base64": compressed,
    "worksheet_member": part,
    "columns": [mapping(1, "amount", "int64"), mapping(2, "note", "string"),
                mapping(3, "label", "string"), mapping(27, "flag", "bool")],
}
expected = {
    "cells": [
        dict(row=2, column=1, address="A2", kind="int64", value=-(1 << 63)),
        dict(row=2, column=3, address="C2", kind="string", value="Север 🚦"),
        dict(row=2, column=27, address="AA2", kind="bool", value=False),
        dict(row=9, column=2, address="B9", kind="string", value=""),
    ],
    "rows": [
        {"row": 2, "amount": -(1 << 63), "label": "Север 🚦", "flag": False},
        {"row": 9, "note": ""},
    ],
}
tick = 9007199254740992
telemetry = {
    "readings": [
        dict(device="A", tick=tick + 1, metric=1, reading=None),
        dict(device="A", tick=tick, metric="1", reading=""),
        dict(device="A", tick=tick, metric=1, reading=(1 << 63) - 1),
    ],
    "columns": [mapping(1, "numeric", "int64", nullable=True), mapping("1", "caption", "string")],
}
timeline = {"rows": [
    {"device": "A", "tick": tick + 1, "numeric": None},
    {"device": "A", "tick": tick, "caption": "", "numeric": (1 << 63) - 1},
]}

with tempfile.TemporaryDirectory(prefix="atomloom-worksheet-pivot-") as directory:
    tmp = Path(directory)
    inputs = tmp / "input.json"

    def commands(name):
        source = here / (name + ".loom")
        portable = tmp / (name + ".json")
        portable.write_bytes(subprocess.check_output([binary, "compile-text", source], timeout=15))
        return ([binary, "run-text", source, "--input", inputs],
                [binary, "run", portable, "--input", inputs])

    def example(commands, data, want=None, fail=None):
        inputs.write_text(json.dumps(data), encoding="utf-8")
        got = [subprocess.run(cmd, capture_output=True, timeout=15) for cmd in commands]
        if fail:
            for result in got:
                assert result.returncode == 1 and not result.stdout, result
                assert json.loads(result.stderr)["code"] == fail, result.stderr
            return
        for result in got:
            assert result.returncode == 0 and not result.stderr, result
        assert got[0].stdout == got[1].stdout
        actual = json.loads(got[0].stdout)
        assert actual == want, actual
        return actual

    workbook = commands("flow")
    actual = example(workbook, worksheet, expected)
    assert type(actual["rows"][0]["flag"]) is bool and type(actual["rows"][0]["amount"]) is int
    example(workbook, dict(worksheet, columns=worksheet["columns"][:-1]), fail="invalid_input")

    streaming = commands("telemetry")
    example(streaming, telemetry, timeline)
    example(streaming, dict(telemetry, readings=telemetry["readings"] + telemetry["readings"][:1]), fail="conflict")
    example(streaming, dict(telemetry, columns=[mapping(1, "numeric", "int64"), telemetry["columns"][1]]),
            fail="invalid_input")

    roundtrip = commands("roundtrip")
    wide = timeline["rows"] + [{"device": "B", "tick": -(1 << 63), "enabled": False}]
    configuration = telemetry["columns"] + [mapping("on", "enabled", "bool")]
    exact_long = [
        dict(device="A", tick=tick + 1, metric=1, reading=None),
        dict(device="A", tick=tick, metric=1, reading=(1 << 63) - 1),
        dict(device="A", tick=tick, metric="1", reading=""),
        dict(device="B", tick=-(1 << 63), metric="on", reading=False),
    ]
    back = example(roundtrip, {"wide": wide, "columns": configuration},
                   {"long": exact_long, "restored": wide})
    assert type(back["long"][-1]["reading"]) is bool
    example(roundtrip, {"wide": [], "columns": configuration}, {"long": [], "restored": []})
    example(roundtrip, {"wide": wide + [wide[0]], "columns": configuration}, fail="conflict")
    example(roundtrip, {"wide": [{"device": "A", "tick": tick}], "columns": configuration},
            fail="invalid_input")
    example(roundtrip, {"wide": [dict(wide[0], undeclared="data")], "columns": configuration},
            fail="invalid_input")

print("Sparse tables: exact worksheet and telemetry pivot plus wide→long→wide; missing stays missing.")
