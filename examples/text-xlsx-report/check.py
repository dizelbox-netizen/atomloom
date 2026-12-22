"""Cross-check an editable stock XLSX report without opening a personal file."""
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
REL = "{http://schemas.openxmlformats.org/package/2006/relationships}"
OFFICE_REL = "{http://schemas.openxmlformats.org/officeDocument/2006/relationships}"


def native(cli, *args, reject=False):
    r = subprocess.run([cli, *args], capture_output=True, timeout=10)
    if reject:
        if r.returncode != 1 or r.stdout or json.loads(r.stderr)["code"] != "invalid_input":
            raise SystemExit("Expected complete refusal")
    elif r.returncode or r.stderr:
        raise SystemExit("Unexpected stock failure")
    return r.stdout


def report(cli, source):
    result = json.loads(native(cli, "run-text", HERE / "flow.loom", "--input", source))
    return base64.b64decode(result["xlsx_base64"], validate=True)


def verify(cli, work, writer=None):
    path, flow = HERE / "input.json", HERE / "flow.loom"
    text = native(cli, "run-text", flow, "--input", path)
    data = report(cli, path)
    if json.loads(text)["exported_rows"] != 2:
        raise SystemExit("Expected two exported data rows")
    canonical = work / "flow.json"
    canonical.write_bytes(native(cli, "compile-text", flow))
    if native(cli, "run", canonical, "--input", path) != text or report(cli, path) != data:
        raise SystemExit("Portable or repeated byte parity differs")
    names = ["[Content_Types].xml", "_rels/.rels", "xl/workbook.xml",
             "xl/_rels/workbook.xml.rels", "xl/worksheets/sheet1.xml"]
    with ZipFile(io.BytesIO(data)) as z:
        if z.namelist() != names or z.testzip() is not None:
            raise SystemExit("Different OPC roster or bad ZIP CRC")
        for name, target in (("_rels/.rels", "xl/workbook.xml"),
                             ("xl/_rels/workbook.xml.rels", "worksheets/sheet1.xml")):
            edges = ET.fromstring(z.read(name)).findall(REL + "Relationship")
            if len(edges) != 1 or edges[0].get("TargetMode") is not None or edges[0].get("Target") != target:
                raise SystemExit("Unexpected workbook relationship")
        workbook = ET.fromstring(z.read("xl/workbook.xml"))
        sheet = workbook.find(NS + "sheets/" + NS + "sheet")
        if sheet is None or sheet.get("name") != "Сверка" or sheet.get(OFFICE_REL + "id") != "rId1":
            raise SystemExit("Exact worksheet name differs")
        root = ET.fromstring(z.read("xl/worksheets/sheet1.xml"))
        rendered = {}
        for cell in root.iter(NS + "c"):
            value = cell.find(NS + "is/" + NS + "t")
            if cell.get("t") != "inlineStr" or value is None or value.get("{http://www.w3.org/XML/1998/namespace}space") != "preserve":
                raise SystemExit("Nonliteral spreadsheet cell")
            rendered[cell.get("r")] = value.text or ""
        if rendered != {"A1": "identifier", "B1": "note", "C1": "literal", "D1": "status",
                        "A2": "0009007199254740993", "B2": " Дом ", "C2": "=1+2", "D2": "",
                        "A3": "9223372036854775807", "B3": "Данные & <text>",
                        "C3": "https://example.invalid/label"}:
            raise SystemExit("Exact data-cell rows, blanks or text differ")
        if root.find(".//" + NS + "f") is not None or root.find(".//" + NS + "hyperlink") is not None:
            raise SystemExit("Unexpected active spreadsheet element")
    if writer is not None:
        source = work / "audit.xlsx"
        source.write_bytes(data)
        cache = work / "cache"
        cache.mkdir()
        r = subprocess.run([writer, "-env:UserInstallation=" + (work / "profile").as_uri(),
                            "--headless", "--norestore", "--nodefault", "--nofirststartwizard",
                            "--convert-to", "csv:Text - txt - csv (StarCalc):44,34,76", "--outdir", work, source],
                           capture_output=True, timeout=30, env={**os.environ, "XDG_CACHE_HOME": str(cache)})
        if r.returncode or not (work / "audit.csv").is_file():
            raise SystemExit("Installed LibreOffice did not read the generated sheet")
        with (work / "audit.csv").open(encoding="utf-8-sig", newline="") as file:
            observed = list(csv.reader(file))
        if [row[:3] for row in observed] != [
            ["identifier", "note", "literal"], ["0009007199254740993", " Дом ", "=1+2"],
            ["9223372036854775807", "Данные & <text>", "https://example.invalid/label"],
        ]:
            raise SystemExit("Independent LibreOffice readback differs")
        print("Installed LibreOffice read back exact synthetic identifiers and literal text.")
    fixture = json.loads(path.read_bytes())
    bad = work / "bad.json"
    for token in (4, True, "_x000A_", "bad\r"):
        fixture["rows"][1]["identifier"] = token
        bad.write_text(json.dumps(fixture))
        native(cli, "run-text", flow, "--input", bad, reject=True)


if __name__ == "__main__":
    if len(sys.argv) not in (2, 4) or len(sys.argv) == 4 and sys.argv[2] not in ("--libreoffice", "--export"):
        raise SystemExit("usage: check.py CLI [--libreoffice SOFFICE | --export INPUT]")
    cli = Path(sys.argv[1]).resolve(strict=True)
    other = Path(sys.argv[3]).resolve(strict=True) if len(sys.argv) == 4 else None
    if len(sys.argv) == 4 and sys.argv[2] == "--export":
        sys.stdout.buffer.write(report(cli, other))
    else:
        with TemporaryDirectory(prefix="atomloom-text-xlsx-") as tmp:
            verify(cli, Path(tmp), other)
        print("XLSX report: exact ordered inline strings, blank/absent, byte parity and whole refusals.")
