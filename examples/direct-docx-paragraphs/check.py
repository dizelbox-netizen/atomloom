"""Generate a literal synthetic DOCX package and check the stock formula."""
import base64
from io import BytesIO
import json
import os
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
import xml.etree.ElementTree as ET
import zipfile

HERE = Path(__file__).resolve().parent
NS = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
BODY = ('<w:p><w:r><w:t xml:space="preserve"> Отчёт &amp; </w:t><w:tab/>'
        '<w:t>готов</w:t><w:br/><w:t>строка</w:t></w:r></w:p><w:p/><w:p>'
        '<w:r><w:t>0009007199254740993</w:t></w:r></w:p>')
def archive(suffix=""):
    payload = BytesIO()
    with zipfile.ZipFile(payload, "w") as file:
        for name, value in {
            "[Content_Types].xml": ('<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">'
                '<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>'
                '<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>'
                '</Types>'),
            "_rels/.rels": ('<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">'
                '<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument"'
                ' Target="word/document.xml"/></Relationships>'),
            "word/document.xml": f'<w:document xmlns:w="{NS}"><w:body>{BODY}{suffix}</w:body></w:document>',
        }.items():
            file.writestr(zipfile.ZipInfo(name), value)
    return payload.getvalue()

def check(cli, work):
    docx = archive()
    ns = lambda tag: "{" + NS + "}" + tag
    with zipfile.ZipFile(BytesIO(docx)) as file:
        root = ET.fromstring(file.read("word/document.xml"))
        got = []
        for par in root.find(ns("body")).findall(ns("p")):
            fields = [node for run in par.findall(ns("r")) for node in run]
            got.append("".join((node.text or "") if node.tag == ns("t") else "\t" if node.tag == ns("tab") else "\n" for node in fields))
    expected = [" Отчёт & \tготов\nстрока", "", "0009007199254740993"]
    if got != expected:
        raise SystemExit("Independent synthetic XML diverged")
    source = work / "input.json"
    flow = HERE / "flow.loom"
    def save(data):
        source.write_text(json.dumps({"docx_base64": base64.b64encode(data).decode("ascii")}))
    def native(*args):
        return subprocess.run([cli, *args], capture_output=True, timeout=10)
    def ok(*args):
        r = native(*args)
        if r.returncode or r.stderr:
            raise SystemExit("Unexpected native refusal")
        return r.stdout
    save(docx)
    out = ok("run-text", flow, "--input", source)
    if json.loads(out) != {"count": 3, "paragraphs": [{"index": i, "text": value} for i, value in enumerate(expected)]}:
        raise SystemExit("Unexpected native document paragraphs")
    portable = work / "flow.json"
    portable.write_bytes(ok("compile-text", flow))
    if ok("run", portable, "--input", source) != out:
        raise SystemExit("Portable bytes differ")
    for unsupported in ("<w:tbl/>", "<w:p><w:del><w:r><w:delText>removed</w:delText></w:r></w:del></w:p>"):
        save(archive(unsupported))
        bad = native("run-text", flow, "--input", source)
        if bad.returncode != 1 or bad.stdout or json.loads(bad.stderr)["code"] != "invalid_input":
            raise SystemExit("Expected document refusal with no partial output")


def proof_writer(cli, work, writer):
    source = work / "plain.txt"
    source.write_text("Plain first paragraph\nSecond plain paragraph\n", encoding="utf-8")
    cache = work / "cache"
    cache.mkdir()
    command = [writer, "-env:UserInstallation=" + (work / "profile").as_uri(),
               "--headless", "--norestore", "--nodefault", "--nofirststartwizard",
               "--convert-to", "docx:Office Open XML Text", "--outdir", work, source]
    exported = subprocess.run(command, capture_output=True, timeout=30,
                              env={**os.environ, "XDG_CACHE_HOME": str(cache)})
    package = work / "plain.docx"
    if exported.returncode or not package.is_file():
        raise SystemExit("Local writer did not export the synthetic fixture")
    with zipfile.ZipFile(package) as archive:
        ns = lambda tag: "{" + NS + "}" + tag
        root = ET.fromstring(archive.read("word/document.xml"))
        body = root.find(ns("body"))
        rows = ["".join(p.itertext()) for p in body.findall(ns("p"))]
        if rows != ["Plain first paragraph", "Second plain paragraph"] or body.find(ns("sectPr")) is None:
            raise SystemExit("Independent writer profile fixture differs")
    inputs = work / "exported.json"
    inputs.write_text(json.dumps({"docx_base64": base64.b64encode(package.read_bytes()).decode("ascii")}))
    result = subprocess.run([cli, "run-text", HERE / "flow.loom", "--input", inputs],
                            capture_output=True, timeout=10)
    if result.returncode or result.stderr or json.loads(result.stdout) != {
        "count": 2, "paragraphs": [{"index": i, "text": text} for i, text in enumerate(rows)],
    }:
        raise SystemExit("Native writer interoperability differs")

if __name__ == "__main__":
    if not (len(sys.argv) == 2 or len(sys.argv) == 4 and sys.argv[2] == "--libreoffice"):
        raise SystemExit("usage: check.py /absolute/path/to/atomloom [--libreoffice /absolute/path/to/soffice]")
    with TemporaryDirectory(prefix="atomloom-wordml-") as tmp:
        cli = Path(sys.argv[1]).resolve(strict=True)
        check(cli, Path(tmp))
        if len(sys.argv) == 4:
            proof_writer(cli, Path(tmp), Path(sys.argv[3]).resolve(strict=True))
            print("Installed LibreOffice: exact two native paragraphs from independent plain-text export.")
    print("Offline WordprocessingML: exact three paragraphs, text/portable parity, no partial unsupported data.")
