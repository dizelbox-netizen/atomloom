"""Cross-format paragraph parity with independent synthetic and optional writer inputs."""
from base64 import b64encode
from io import BytesIO
import json
import os
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
from zipfile import ZipFile, ZipInfo

HERE = Path(__file__).resolve().parent
EXPECTED = {"exact": True, "differing_ordinals": [], "docx_count": 3, "odt_count": 3}
DOCX = """<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>
<w:p><w:r><w:t>Plain  first</w:t><w:tab/><w:t>paragraph</w:t></w:r></w:p>
<w:p/><w:p><w:r><w:t>Second plain paragraph</w:t></w:r></w:p>
</w:body></w:document>"""
ODT = """<o:document-content o:version="1.3" xmlns:o="urn:oasis:names:tc:opendocument:xmlns:office:1.0"
xmlns:t="urn:oasis:names:tc:opendocument:xmlns:text:1.0"><o:body><o:text>
<t:p>Plain <t:s/>first<t:tab/>paragraph</t:p><t:p/><t:p>Second plain paragraph</t:p>
</o:text></o:body></o:document-content>"""


def package(name, xml):
    stream = BytesIO()
    with ZipFile(stream, "w") as archive:
        archive.writestr(ZipInfo(name), xml)
    return stream.getvalue()


def check(cli, work, writer):
    source = work / "pair.json"
    flow = HERE / "flow.loom"
    def store(word, odf):
        source.write_text(json.dumps({"docx_base64": b64encode(word).decode("ascii"),
                                      "odt_base64": b64encode(odf).decode("ascii")}))
    def native(*args, refuse=False):
        r = subprocess.run([cli, *args], capture_output=True, timeout=10)
        if refuse:
            if r.returncode != 1 or r.stdout or json.loads(r.stderr)["code"] != "invalid_input":
                raise SystemExit("Expected complete refusal")
        elif r.returncode or r.stderr:
            raise SystemExit("Unexpected native failure")
        return r.stdout
    args = ("run-text", flow, "--input", source)
    word = package("word/document.xml", DOCX)
    store(word, package("content.xml", ODT))
    first = native(*args)
    if json.loads(first) != EXPECTED:
        raise SystemExit("Exact equality differs")
    compiled = work / "portable.json"
    compiled.write_bytes(native("compile-text", flow))
    if native("run", compiled, "--input", source) != first:
        raise SystemExit("Portable result differs")

    def changed():
        expected = {**EXPECTED, "exact": False, "differing_ordinals": [{
            "id": 2, "before": {"index": 2, "text": "Second plain paragraph"},
            "after": {"index": 2, "text": "Changed plain paragraph"},
        }]}
        if json.loads(native(*args)) != expected:
            raise SystemExit("Exact changed ordinal evidence differs")
    store(word, package("content.xml", ODT.replace("Second plain paragraph", "Changed plain paragraph")))
    changed()
    store(word, package("content.xml", ODT.replace("</o:text>", "<t:sequence/></o:text>")))
    native(*args, refuse=True)
    if writer is None:
        return

    cache = work / "cache"
    cache.mkdir()
    def export(stem, text, format):
        source_text = work / (stem + ".txt")
        source_text.write_text("Plain  first\tparagraph\n\n" + text + "\n", encoding="utf-8")
        r = subprocess.run([writer, "-env:UserInstallation=" + (work / "profile").as_uri(),
                            "--headless", "--norestore", "--nodefault", "--nofirststartwizard",
                            "--convert-to", format, "--outdir", work, source_text],
                           capture_output=True, timeout=30, env={**os.environ, "XDG_CACHE_HOME": str(cache)})
        destination = work / (stem + "." + format.split(":")[0])
        if r.returncode or not destination.is_file():
            raise SystemExit("Installed Writer did not export the synthetic source")
        return destination.read_bytes()
    word = export("plain", "Second plain paragraph", "docx:Office Open XML Text")
    odf = export("plain", "Second plain paragraph", "odt:writer8")
    store(word, odf)
    if json.loads(native(*args)) != EXPECTED:
        raise SystemExit("Installed Writer formats differ")
    store(word, export("changed", "Changed plain paragraph", "odt:writer8"))
    changed()
    print("Installed LibreOffice: exact DOCX/ODT parity and one changed ordinal.")


if __name__ == "__main__":
    if not (len(sys.argv) == 2 or len(sys.argv) == 4 and sys.argv[2] == "--libreoffice"):
        raise SystemExit("usage: check.py /absolute/path/to/atomloom [--libreoffice /absolute/path/to/soffice]")
    with TemporaryDirectory(prefix="atomloom-document-parity-") as tmp:
        check(Path(sys.argv[1]).resolve(strict=True), Path(tmp),
              Path(sys.argv[3]).resolve(strict=True) if len(sys.argv) == 4 else None)
    print("Offline cross-format text: three paragraphs, exact mismatch evidence, portable parity, no partial refusal.")
