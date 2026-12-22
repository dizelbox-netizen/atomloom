"""Compare warehouse CSV parsing and text XLSX against independent programs."""
import base64
import csv
import io
import json
import os
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
import xml.etree.ElementTree as ET
from zipfile import ZipFile

HERE = Path(__file__).resolve().parent
NS = "{http://schemas.openxmlformats.org/spreadsheetml/2006/main}"
SOURCE = [
    ("sku", "description", "quantity", "location"),
    ("0009007199254740993", " Фильтр, блок\nвторая строка ", "9223372036854775807", "North"),
    ("0002", "", "0", "South"),
    ("0003", "NULL", "-9223372036854775808", " East "),
]
REPORT = [
    ["location", "sku", "quantity", "description"],
    ["North", "0009007199254740993", "9223372036854775807", " Фильтр, блок\nвторая строка "],
    ["South", "0002", "0", ""],
    [" East ", "0003", "-9223372036854775808", "NULL"],
]

def generated(rows):
    result = io.StringIO(newline="")
    csv.writer(result, lineterminator="\n").writerows(rows)
    return result.getvalue()

def native(cli, *args, refusal=False):
    r = subprocess.run([cli, *args], capture_output=True, timeout=10)
    if refusal:
        if r.returncode != 1 or r.stdout or json.loads(r.stderr)["code"] != "invalid_input":
            raise SystemExit("Expected full input refusal")
    elif r.returncode or r.stderr:
        raise SystemExit("Unexpected stock CSV report failure")
    return r.stdout

def stock_run(cli, path):
    return native(cli, "run-text", HERE / "flow.loom", "--input", path)

def verify(cli, work, writer=None):
    fixture = HERE / "input.json"
    if json.loads(fixture.read_bytes()) != {"text": generated(SOURCE)}:
        raise SystemExit("Python CSV producer disagrees with fixture bytes")
    first = stock_run(cli, fixture)
    output = json.loads(first)
    if output["exported_rows"] != 3:
        raise SystemExit("Exact CSV row count differs")
    data = base64.b64decode(output["xlsx_base64"], validate=True)
    portable = work / "compiled.json"
    portable.write_bytes(native(cli, "compile-text", HERE / "flow.loom"))
    if native(cli, "run", portable, "--input", fixture) != first:
        raise SystemExit("Portable and Loom output differ")
    with ZipFile(io.BytesIO(data)) as workbook:
        root = ET.fromstring(workbook.read("xl/worksheets/sheet1.xml"))
        observed = {}
        for cell in root.iter(NS + "c"):
            text = cell.find(NS + "is/" + NS + "t")
            if text is None or cell.get("t") != "inlineStr":
                raise SystemExit("Native output did not remain literal text")
            observed[cell.get("r")] = text.text or ""
        expected = {f"{col}{idx}": value
                    for idx, row in enumerate(REPORT, 1) for col, value in zip("ABCD", row)}
        if observed != expected or observed.get("D3") != "":
            raise SystemExit("Exact report fields/order or empty cell differs")
    if writer is not None:
        workbook = work / "warehouse.xlsx"
        workbook.write_bytes(data)
        cache = work / "cache"
        cache.mkdir()
        r = subprocess.run([writer, "-env:UserInstallation=" + (work / "profile").as_uri(),
                            "--headless", "--norestore", "--nodefault", "--nofirststartwizard",
                            "--convert-to", "csv:Text - txt - csv (StarCalc):44,34,76", "--outdir", work, workbook],
                           capture_output=True, timeout=30, env={**os.environ, "XDG_CACHE_HOME": str(cache)})
        if r.returncode or not (work / "warehouse.csv").is_file():
            raise SystemExit("Isolated LibreOffice import failed")
        with (work / "warehouse.csv").open(encoding="utf-8-sig", newline="") as file:
            imported = [row + [""] * (4 - len(row)) for row in csv.reader(file)]
        if imported != REPORT:
            raise SystemExit("Independent LibreOffice text readback differs")
        print("Installed LibreOffice: exact UTF-8 and int64-text report readback.")
    invalid = work / "bad.json"
    for rows in [
        [("description", "sku", "quantity", "location"), *SOURCE[1:]],
        [("sku", "description", "quantity", "location", "extra"), (*SOURCE[1], "bad")],
        [*SOURCE, ("short", "", "1")],
        *[[*SOURCE, ("new", "", token, "cell")] for token in ("+1", "01", "9223372036854775808", "")],
    ]:
        invalid.write_text(json.dumps({"text": generated(rows)}, ensure_ascii=False))
        native(cli, "run-text", HERE / "flow.loom", "--input", invalid, refusal=True)


if __name__ == "__main__":
    if len(sys.argv) not in (2, 4) or len(sys.argv) == 4 and sys.argv[2] not in ("--libreoffice", "--export"):
        raise SystemExit("usage: check.py CLI [--libreoffice SOFFICE | --export INPUT]")
    cli = Path(sys.argv[1]).resolve(strict=True)
    other = Path(sys.argv[3]).resolve(strict=True) if len(sys.argv) == 4 else None
    if len(sys.argv) == 4 and sys.argv[2] == "--export":
        sys.stdout.buffer.write(base64.b64decode(json.loads(stock_run(cli, other))["xlsx_base64"], validate=True))
    else:
        with TemporaryDirectory(prefix="atomloom-warehouse-report-") as tmp:
            verify(cli, Path(tmp), other)
        print("Warehouse CSV-to-XLSX: ordered exact text and two signed bounds, no output for malformed data.")
