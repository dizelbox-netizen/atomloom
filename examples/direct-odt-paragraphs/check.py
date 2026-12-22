"""Check supplied synthetic ODT text and optional installed Writer output."""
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
OFFICE = "urn:oasis:names:tc:opendocument:xmlns:office:1.0"
TEXT = "urn:oasis:names:tc:opendocument:xmlns:text:1.0"


def package(body):
    payload = BytesIO()
    with ZipFile(payload, "w") as z:
        xml = (f'<o:document-content o:version="1.3" xmlns:o="{OFFICE}" xmlns:t="{TEXT}">'
               f'<o:body><o:text>{body}</o:text></o:body></o:document-content>')
        z.writestr(ZipInfo("content.xml"), xml)
    return payload.getvalue()


def verify(cli, work, writer=None):
    source = work / "input.json"
    flow = HERE / "flow.loom"
    def store(content):
        source.write_text(json.dumps({"odt_base64": b64encode(content).decode("ascii")}))
    def call(*args, reject=False):
        r = subprocess.run([cli, *args], capture_output=True, timeout=10)
        if reject:
            if r.returncode != 1 or r.stdout or json.loads(r.stderr)["code"] != "invalid_input":
                raise SystemExit("Expected complete native refusal")
            return
        if r.returncode or r.stderr:
            raise SystemExit("Unexpected native failure")
        return r.stdout
    args = ("run-text", flow, "--input", source)
    def expected(*lines):
        return {"count": len(lines), "paragraphs": [{"index": i, "text": text} for i, text in enumerate(lines)]}
    body = '<t:p>  Alpha  <t:span> beta </t:span><t:s t:c="2"/><t:tab/><t:line-break/> tail<t:s/> </t:p><t:p/>'
    store(package(body))
    raw = call(*args)
    if json.loads(raw) != expected("Alpha beta   \t\n tail ", ""):
        raise SystemExit("Exact synthetic whitespace differs")
    portable = work / "flow.json"
    portable.write_bytes(call("compile-text", flow))
    if call("run", portable, "--input", source) != raw:
        raise SystemExit("Portable parity differs")
    for tail in ("<t:p><t:a>link</t:a></t:p>", "<t:p><t:sequence/></t:p>"):
        store(package(body + tail))
        call(*args, reject=True)
    if writer is None:
        return
    plain = work / "plain.txt"
    plain.write_text("Plain  first\tparagraph\nSecond plain paragraph\n", encoding="utf-8")
    cache = work / "cache"
    cache.mkdir()
    r = subprocess.run([writer, "-env:UserInstallation=" + (work / "profile").as_uri(), "--headless",
                        "--norestore", "--nodefault", "--nofirststartwizard", "--convert-to",
                        "odt:writer8", "--outdir", work, plain], capture_output=True, timeout=30,
                       env={**os.environ, "XDG_CACHE_HOME": str(cache)})
    exported = work / "plain.odt"
    if r.returncode or not exported.is_file():
        raise SystemExit("Installed Writer did not produce the synthetic ODT fixture")
    store(exported.read_bytes())
    if json.loads(call(*args)) != expected("Plain  first\tparagraph", "Second plain paragraph"):
        raise SystemExit("Output differs from the original fixture text")
    print("Installed LibreOffice ODT: exact two native paragraphs with explicit double space and tab.")


if __name__ == "__main__":
    if not (len(sys.argv) == 2 or len(sys.argv) == 4 and sys.argv[2] == "--libreoffice"):
        raise SystemExit("usage: check.py /absolute/path/to/atomloom [--libreoffice /absolute/path/to/soffice]")
    with TemporaryDirectory(prefix="atomloom-odf-") as work:
        verify(Path(sys.argv[1]).resolve(strict=True), Path(work),
               Path(sys.argv[3]).resolve(strict=True) if len(sys.argv) == 4 else None)
    print("Offline ODT: exact whitespace, blank paragraph, portable parity and whole-output refusal.")
