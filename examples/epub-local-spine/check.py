"""Independent OCF ZIP fixture; exact text/portable parity and XML payload check."""
import base64
import io
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import xml.etree.ElementTree as ET
import zipfile

C = "urn:oasis:names:tc:opendocument:xmlns:container"
P = "http://www.idpf.org/2007/opf"
H = "http://www.w3.org/1999/xhtml"
here = Path(__file__).resolve().parent
binary = Path(sys.argv[1]).resolve(strict=True)
source = here / "flow.loom"

def fixture(opf_path, omit=None, double=False, broken=False):
    folder = opf_path.rpartition("/")[0]
    folder = folder + "/" if folder else ""
    container = f'<container xmlns="{C}" version="1.0"><rootfiles><rootfile full-path="{opf_path}" media-type="application/oebps-package+xml"/>'
    if double:
        container += '<rootfile full-path="decoy.opf" media-type="application/oebps-package+xml"/>'
    container += '</rootfiles></container>'
    metadata = '<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="uid">urn:example:owned-fixture</dc:identifier><dc:language>en</dc:language><dc:title>Owned fixture</dc:title><meta property="dcterms:modified">2026-01-01T00:00:00Z</meta></metadata>'
    opf = f'<package xmlns="{P}" version="3.0" unique-identifier="uid">{metadata}<manifest><item id="end" href="text/b.xhtml" media-type="application/xhtml+xml"/><item id="start" href="text/a.xhtml" media-type="application/xhtml+xml"/><item id="extra" href="notes.xhtml" media-type="application/xhtml+xml"/><item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/></manifest><spine><itemref idref="start"/><itemref idref="extra" linear="no"/><itemref idref="end"/></spine></package>'
    if broken:
        opf = opf.replace('href="notes.xhtml"', 'href="https://example.invalid/notes.xhtml"')
    decoy = opf.replace('id="start"', 'id="decoy"').replace('idref="start"', 'idref="decoy"')
    def xhtml(body):
        return f'<html xmlns="{H}"><head><title>Owned fixture</title></head><body>{body}</body></html>'
    chapters = {"start": (folder+"text/a.xhtml", xhtml("<p>Первый, не второй.</p>")),
                "extra": (folder+"notes.xhtml", xhtml("<p>Supplement.</p>")),
                "end": (folder+"text/b.xhtml", xhtml("<p>Последний.</p>"))}
    buf = io.BytesIO()
    # ZIP order and manifest order differ from spine order. Include an unbound OPF.
    with zipfile.ZipFile(buf, "w", compression=zipfile.ZIP_DEFLATED) as z:
        z.writestr("mimetype", "application/epub+zip", compress_type=zipfile.ZIP_STORED)
        z.writestr("decoy.opf", decoy)
        z.writestr("META-INF/container.xml", container)
        z.writestr(opf_path, opf)
        for i in ("end", "start", "extra"):
            if i != omit:
                z.writestr(*chapters[i])
        z.writestr(folder+"nav.xhtml", xhtml('<nav xmlns:epub="http://www.idpf.org/2007/ops" epub:type="toc"><ol><li><a href="text/a.xhtml">Start</a></li></ol></nav>'))
    raw = buf.getvalue()
    with zipfile.ZipFile(io.BytesIO(raw)) as verify:
        root = ET.fromstring(verify.read("META-INF/container.xml"))
        assert root.find(f"./{{{C}}}rootfiles/{{{C}}}rootfile").get("full-path") == opf_path
        assert verify.read(opf_path) == opf.encode()
        assert opf_path != "decoy.opf" and b'idref="decoy"' in verify.read("decoy.opf")
        assert verify.testzip() is None
    return base64.b64encode(raw).decode(), chapters

with tempfile.TemporaryDirectory(prefix="epub-spine-parity-") as tmp:
    portable, inputs = Path(tmp)/"portable.json", Path(tmp)/"input.json"
    compiled = subprocess.check_output([binary,"compile-text",source],timeout=15)
    assert json.loads(compiled) == json.loads((here/"flow.loom.json").read_bytes())
    portable.write_bytes(compiled)
    args = ([binary,"run-text",source,"--input",inputs], [binary,"run",portable,"--input",inputs])
    def run(data, name, expected=None, fail_node=None):
        inputs.write_text(json.dumps({"archive_base64":data,"chapter_id":name}),encoding="utf-8")
        results=[subprocess.run(cmd,capture_output=True,timeout=15) for cmd in args]
        if fail_node is not None:
            assert all(r.returncode == 1 and not r.stdout and json.loads(r.stderr)["node"] == fail_node for r in results), results
            return
        assert all(r.returncode == 0 and not r.stderr for r in results), results
        got=[json.loads(r.stdout) for r in results]
        assert got == [expected,expected], got
        assert ET.fromstring(got[0]["chapter_xhtml"]).findtext(f".//{{{H}}}p") == ET.fromstring(expected["chapter_xhtml"]).findtext(f".//{{{H}}}p")
    for opf in ("Books/Vol/package.opf","package.opf"):
        data, ch=fixture(opf)
        spine=[{"id":i,"member_path":ch[i][0],"linear":i!="extra"} for i in ("start","extra","end")]
        for name in ("start","extra","end"):
            run(data,name,{"opf_member":opf,"spine":spine,"chapter_member":ch[name][0],"chapter_xhtml":ch[name][1]})
        run(data,"decoy",fail_node="chapter_paths")
        run(data,"nav",fail_node="chapter_paths")
    run(fixture("Books/Vol/package.opf",omit="start")[0],"start",fail_node="chapter_xhtml")
    run(fixture("Books/Vol/package.opf",double=True)[0],"start",fail_node="opf_paths")
    run(fixture("Books/Vol/package.opf",broken=True)[0],"start",fail_node="spine")
print("EPUB spine: 6 successful and 7 failing fixtures agree in text and portable runs.")
