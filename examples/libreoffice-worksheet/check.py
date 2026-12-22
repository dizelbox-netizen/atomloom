"""Verify one fixed, independently exported two-tab workbook."""
import argparse
import base64
import hashlib
import io
import json
import os
from pathlib import Path
import re
import subprocess
from tempfile import TemporaryDirectory
import xml.etree.ElementTree as ET
import zipfile

HERE = Path(__file__).resolve().parent
DEFAULT_WRITER = Path("/Applications/LibreOffice.app/Contents/MacOS/soffice")
MAIN = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
DOCREL = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
PKGREL = "http://schemas.openxmlformats.org/package/2006/relationships"
SHEET, OTHER = "Сверка", "Другой лист"
TARGET = "xl/worksheets/sheet2.xml"
BOUND = 256 << 10
SOURCE_SHA = "1a42107296b16d53ebdcaaedc1ba0b78adecac615145cb813899e360b1e9d573"


def cell(row, column, kind, value):
    return {"row": row, "column": column, "address": chr(64 + column) + str(row),
            "kind": kind, "value": value}


GOLDEN = {"member": TARGET, "cells": [
    *(cell(1, n, "string", value) for n, value in enumerate(
        ("Код", "Объект", "Ноль", "Пустой текст", "Пропуск", "Сумма"), 1)),
    cell(2, 1, "string", "0009007199254740993"), cell(2, 2, "string", "Дом"),
    cell(2, 3, "int64", 0), cell(2, 4, "string", ""), cell(2, 6, "int64", 1500000),
]}
DECOY = {"member": "xl/worksheets/sheet1.xml", "cells": [cell(1, 1, "string", "NOT THE REPORT")]}


def xml_part(z, name):
    item = z.getinfo(name)
    assert 0 < item.file_size <= BOUND and not item.is_dir()
    with z.open(item) as body:
        raw = body.read(BOUND + 1)
    assert len(raw) == item.file_size and b"<!DOCTYPE" not in raw and b"<!ENTITY" not in raw
    return ET.fromstring(raw)


def oracle(raw):
    with zipfile.ZipFile(io.BytesIO(raw)) as z:
        names = z.namelist()
        assert len(names) <= 64 and len(names) == len(set(names))
        assert not any("externalLink" in n or "vbaProject" in n for n in names)
        book, rels, table = (xml_part(z, n) for n in (
            "xl/workbook.xml", "xl/_rels/workbook.xml.rels", "xl/sharedStrings.xml"))
        sheets = {s.attrib["name"]: s.attrib["{" + DOCREL + "}id"]
                  for s in book.findall(f"./{{{MAIN}}}sheets/{{{MAIN}}}sheet")}
        assert set(sheets) == {SHEET, OTHER} and len(set(sheets.values())) == 2
        relationships = {r.attrib["Id"]: r.attrib for r in rels.findall(f"{{{PKGREL}}}Relationship")}
        strings = []
        for entry in table.findall(f"{{{MAIN}}}si"):
            assert len(entry) == 1 and entry[0].tag == f"{{{MAIN}}}t"
            strings.append(entry[0].text or "")
        assert table.attrib["count"] == table.attrib["uniqueCount"] == str(len(strings)) == "10"

        def select(name):
            relationship = relationships[sheets[name]]
            target = relationship["Target"]
            assert relationship["Type"] == DOCREL + "/worksheet" and "TargetMode" not in relationship
            assert re.fullmatch(r"worksheets/sheet[12]\.xml", target)
            member = "xl/" + target
            sheet = xml_part(z, member)
            if name == OTHER:
                page = sheet.find(f"{{{MAIN}}}pageSetup")
                assert page is not None
                assert (page.get("firstPageNumber"), page.get("useFirstPageNumber")) == ("1", "true")
            rows = []
            raw_cells = {}
            for row in sheet.findall(f"./{{{MAIN}}}sheetData/{{{MAIN}}}row"):
                for c in row.findall(f"{{{MAIN}}}c"):
                    addr = c.attrib["r"]
                    assert re.fullmatch(r"[A-F][12]", addr) and addr not in raw_cells
                    source = c.findtext(f"{{{MAIN}}}v")
                    assert source is not None and c.find(f"{{{MAIN}}}f") is None
                    kind = c.attrib.get("t", "n")
                    raw_cells[addr] = (kind, source)
                    if kind == "s":
                        assert re.fullmatch(r"[0-9]+", source) and int(source) < len(strings)
                        typed, value = "string", strings[int(source)]
                    else:
                        assert kind == "n" and re.fullmatch(r"(0|-?[1-9][0-9]*)", source)
                        typed, value = "int64", int(source)
                    rows.append(cell(int(addr[1]), ord(addr[0])-64, typed, value))
            return {"member": member, "cells": rows}, raw_cells

        report, raw_cells = select(SHEET)
        sentinel, _ = select(OTHER)
        assert report == GOLDEN and sentinel == DECOY
        assert raw_cells["A2"][0] == raw_cells["B2"][0] == raw_cells["D2"][0] == "s"
        assert raw_cells["C2"] == ("n", "0") and raw_cells["F2"] == ("n", "1500000")
        assert "E2" not in raw_cells


def write_sheet(writer, work):
    src, output, home, profile = (work / n for n in ("two-sheets.fods", "out", "home", "profile"))
    output.mkdir()
    home.mkdir()
    with (HERE / src.name).open("rb") as fixture:
        source = fixture.read(BOUND + 1)
    assert 0 < len(source) <= BOUND and hashlib.sha256(source).hexdigest() == SOURCE_SHA
    src.write_bytes(source)
    env = {"HOME": str(home), "PATH": os.defpath, "TMPDIR": str(work),
           "XDG_CONFIG_HOME": str(home / "config"), "XDG_CACHE_HOME": str(home / "cache")}
    flags = [writer, "-env:UserInstallation=" + profile.as_uri(), "--headless",
             "--nologo", "--nodefault", "--norestore"]
    version = subprocess.run([*flags, "--version"], env=env, cwd=work,
                             capture_output=True, timeout=20, check=True)
    result = subprocess.run([*flags, "--convert-to", "xlsx:Calc MS Excel 2007 XML",
                             "--outdir", output, src], env=env, cwd=work,
                            capture_output=True, timeout=40)
    path = output / "two-sheets.xlsx"
    assert result.returncode == 0 and path.is_file(), "the fixed synthetic export could not be produced"
    with path.open("rb") as f:
        raw = f.read(BOUND + 1)
    assert 0 < len(raw) <= BOUND
    name = version.stdout.decode("utf-8").strip()
    assert name.startswith("LibreOffice ")
    return raw, name


def native_check(binary, raw, work):
    source = HERE / "flow.loom"
    workflow, inputs = work / "portable.json", work / "inputs.json"

    def run(args):
        return subprocess.run([binary, *args], cwd=work, stdin=subprocess.DEVNULL,
                              capture_output=True, timeout=15)

    compiled = run(["compile-text", source])
    assert compiled.returncode == 0 and compiled.stderr == b"", compiled.stderr
    workflow.write_bytes(compiled.stdout)
    def check(name, expected, *, data=raw, failure_node=None):
        archive = base64.b64encode(data).decode("ascii")
        inputs.write_text(json.dumps({"archive_base64": archive, "sheet_name": name}), encoding="utf-8")
        runs = [run([cmd, file, "--input", inputs])
                for cmd, file in (("run-text", source), ("run", workflow))]
        if expected is None:
            for result in runs:
                assert result.returncode == 1 and result.stdout == b""
                failure = json.loads(result.stderr)
                assert (failure["code"], failure["node"]) == ("invalid_input", failure_node)
            return
        assert all(result.returncode == 0 and result.stderr == b"" for result in runs), runs[0].stderr
        assert runs[0].stdout == runs[1].stdout
        output = json.loads(runs[0].stdout)
        assert json.dumps(output, sort_keys=True) == json.dumps(expected, sort_keys=True)

    check(SHEET, GOLDEN)
    check(OTHER, DECOY)
    check("сверка", None, failure_node="member")

    # Mutate only the generated synthetic ZIP in memory, to prove the
    # stock formula gives no partial outputs when the required table is absent.
    broken = io.BytesIO()
    with zipfile.ZipFile(io.BytesIO(raw)) as original, zipfile.ZipFile(broken, "w") as target:
        for item in original.infolist():
            if item.filename != "xl/sharedStrings.xml":
                assert item.file_size <= BOUND
                target.writestr(item, original.read(item))
    check(SHEET, None, data=broken.getvalue(), failure_node="strings_xml")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("atomloom", nargs="?", type=Path)
    parser.add_argument("--soffice", type=Path, default=DEFAULT_WRITER)
    parser.add_argument("--writer-only", action="store_true")
    args = parser.parse_args()
    if args.writer_only == (args.atomloom is not None):
        parser.error("pass one stock CLI path or --writer-only")
    writer = args.soffice.resolve(strict=True)
    binary = args.atomloom.resolve(strict=True) if args.atomloom else None
    with TemporaryDirectory(prefix="atomloom-libreoffice-worksheet-") as tmp:
        work = Path(tmp)
        raw, version = write_sheet(writer, work)
        oracle(raw)
        print(f"{version}: exact ZIP relation and typed cell oracle verified.")
        if binary is not None:
            native_check(binary, raw, work)
            print("Native .loom and portable JSON select both exact worksheets/cells; wrong name and missing shared table rejected without partial output.")


if __name__ == "__main__":
    main()
