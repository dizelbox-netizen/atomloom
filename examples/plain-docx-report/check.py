"""Check deterministic WordprocessingML from stock using independent XML and Writer."""
from base64 import b64decode
from io import BytesIO
import json
import os
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
from zipfile import ZipFile
import xml.etree.ElementTree as ET

HERE = Path(__file__).resolve().parent
WORD = "{http://schemas.openxmlformats.org/wordprocessingml/2006/main}"
REL = "{http://schemas.openxmlformats.org/package/2006/relationships}"
EXPECTED = [" Отчёт & <проверка> ", "", "line one\tvalue\nline two\n", "=1+2", "https://example.invalid/example"]

def native(cli, *args, error=None):
    r = subprocess.run([cli, *args], capture_output=True, timeout=10)
    if error:
        if r.returncode != 1 or r.stdout or json.loads(r.stderr)["code"] != error:
            raise SystemExit("Expected DOCX refusal without bytes")
    elif r.returncode or r.stderr:
        raise SystemExit("Unexpected stock DOCX failure")
    return r.stdout

def run(cli, source):
    return native(cli, "run-text", HERE / "flow.loom", "--input", source)

def writer_readback(writer, work, data):
    path = work / "plain-report.docx"
    path.write_bytes(data)
    cache = work / "cache"
    cache.mkdir()
    reexport = work / "reexport"
    reexport.mkdir()
    r = subprocess.run([writer, "-env:UserInstallation=" + (work / "profile").as_uri(),
                        "--headless", "--norestore", "--nodefault", "--nofirststartwizard",
                        "--convert-to", "docx:Office Open XML Text", "--outdir", reexport, path],
                       env={**os.environ, "XDG_CACHE_HOME": str(cache)}, capture_output=True, timeout=30)
    saved = reexport / path.name
    if r.returncode or not saved.is_file():
        raise SystemExit("Isolated LibreOffice did not reopen synthetic DOCX")

    # Inspect the actual rebuilt main XML, not the original package.
    with ZipFile(saved) as output:
        tree = ET.fromstring(output.read("word/document.xml"))
        observed = []
        for p in tree.findall(WORD + "body/" + WORD + "p"):
            parts = []
            for node in p.iter():
                if node.tag == WORD + "t":
                    parts.append(node.text or "")
                elif node.tag == WORD + "tab":
                    parts.append("\t")
                elif node.tag in (WORD + "br", WORD + "cr"):
                    parts.append("\n")
            observed.append("".join(parts))
        if observed != EXPECTED:
            raise SystemExit("LibreOffice exact logical paragraph readback differs")
    print("Installed LibreOffice reopened and re-exported all 5 exact synthetic logical paragraphs.")


def check(cli, work, writer=None):
    fixture = HERE / "input.json"
    stock = run(cli, fixture)
    result = json.loads(stock)
    data = b64decode(result["docx_base64"], validate=True)
    if result["reviewed_paragraphs"] != [{"index": i, "text": p} for i, p in enumerate(EXPECTED)] or result["count"] != 5:
        raise SystemExit("Stock reader parity differs")
    bundle = work / "flow.json"
    bundle.write_bytes(native(cli, "compile-text", HERE / "flow.loom"))
    if native(cli, "run", bundle, "--input", fixture) != stock or run(cli, fixture) != stock:
        raise SystemExit("Portable and repeated bytes differ")
    with ZipFile(BytesIO(data)) as archive:
        if archive.namelist() != ["[Content_Types].xml", "_rels/.rels", "word/document.xml"] or archive.testzip() is not None:
            raise SystemExit("Unexpected closed DOCX package")
        link = list(ET.fromstring(archive.read("_rels/.rels")))
        if len(link) != 1 or link[0].tag != REL + "Relationship" or (
            link[0].get("Target") != "word/document.xml" or link[0].get("TargetMode") is not None
        ):
            raise SystemExit("Unexpected relationship")
        root = ET.fromstring(archive.read("word/document.xml"))
        paragraphs = []
        for p in root.findall(WORD + "body/" + WORD + "p"):
            segments = []
            for child in p:
                if child.tag != WORD + "r":
                    raise SystemExit("Unexpected Word run element")
                for node in child:
                    if node.tag == WORD + "t" and node.get("{http://www.w3.org/XML/1998/namespace}space") == "preserve":
                        segments.append(node.text or "")
                    elif node.tag in (WORD + "tab", WORD + "br"):
                        segments.append("\t" if node.tag == WORD + "tab" else "\n")
                    else:
                        raise SystemExit("Unexpected Word text element")
            paragraphs.append("".join(segments))
        if paragraphs != EXPECTED:
            raise SystemExit("Independent logical paragraph oracle differs")
    if writer:
        writer_readback(writer, work, data)
    path = work / "bad.json"
    for bad, error in (([], "invalid_input"), (["ok", 1], "invalid_input"),
                       (["ok", "\r"], "invalid_input"), (["ok", "\x00"], "invalid_input"),
                       (["ok", "\t" * 16380], "limit")):
        path.write_text(json.dumps({"paragraphs": bad}))
        native(cli, "run-text", HERE / "flow.loom", "--input", path, error=error)

if __name__ == "__main__":
    if len(sys.argv) not in (2, 4) or len(sys.argv) == 4 and sys.argv[2] not in ("--libreoffice", "--export"):
        raise SystemExit("usage: check.py CLI [--libreoffice SOFFICE | --export INPUT]")
    cli = Path(sys.argv[1]).resolve(strict=True)
    option = Path(sys.argv[3]).resolve(strict=True) if len(sys.argv) == 4 else None
    if len(sys.argv) == 4 and sys.argv[2] == "--export":
        sys.stdout.buffer.write(b64decode(json.loads(run(cli, option))["docx_base64"], validate=True))
    else:
        with TemporaryDirectory(prefix="atomloom-docx-report-") as tmp:
            check(cli, Path(tmp), option)
        print("DOCX checked: exact OPC package, native paragraph parity, no partial output.")
