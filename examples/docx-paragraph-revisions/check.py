"""Independently check the paragraph diff for two synthetic DOCX snapshots."""
import base64
from io import BytesIO
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
from zipfile import ZipFile, ZipInfo

HERE = Path(__file__).resolve().parent
HEADING = '<w:p><w:r><w:t>Heading</w:t><w:br/><w:t>subheading</w:t></w:r></w:p>'
STYLED = HEADING.replace("<w:p>", '<w:p><w:pPr><w:pStyle w:val="PreformattedText"/></w:pPr>', 1)
BLANK = "<w:p/>"
TEXT = lambda value: "<w:p><w:r><w:t>" + value + "</w:t></w:r></w:p>"


def package(profile):
    buffer = BytesIO()
    root = ('<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">'
            '<w:body>' + profile + '</w:body></w:document>')
    with ZipFile(buffer, "w") as zip_file:
        zip_file.writestr(ZipInfo("word/document.xml"), root)
    return base64.b64encode(buffer.getvalue()).decode("ascii")


def span(kind, before, after, lines):
    return {"kind": kind, "before_start": before[0], "before_end": before[1], "after_start": after[0],
            "after_end": after[1], "paragraphs": lines}


def check(cli, scratch):
    path = scratch / "input.json"
    flow = HERE / "flow.loom"
    def write(before, after):
        path.write_text(json.dumps({"before_docx_base64": package(before), "after_docx_base64": package(after)}))
    def call(*args, reject=False):
        r = subprocess.run([cli, *args], capture_output=True, timeout=10)
        if reject:
            if r.returncode != 1 or r.stdout or json.loads(r.stderr)["code"] != "invalid_input":
                raise SystemExit("Expected complete refusal")
            return
        if r.returncode or r.stderr:
            raise SystemExit("Unexpected native error")
        return r.stdout
    args = ("run-text", flow, "--input", path)
    old = HEADING + BLANK + TEXT("old") + TEXT("tail")
    new = STYLED + BLANK + TEXT("new") + TEXT("tail")
    write(old, new)
    raw = call(*args)
    expected = [
        span("equal", (0, 2), (0, 2), ["Heading\nsubheading", ""]),
        span("add", (2, 2), (2, 3), ["new"]),
        span("remove", (2, 3), (3, 3), ["old"]),
        span("equal", (3, 4), (3, 4), ["tail"]),
    ]
    if json.loads(raw) != {"paragraph_ranges": expected}:
        raise SystemExit("Unexpected paragraph ranges")
    portable = scratch / "compiled.json"
    portable.write_bytes(call("compile-text", flow))
    if call("run", portable, "--input", path) != raw:
        raise SystemExit("Text/portable parity differs")
    write(HEADING, STYLED)
    if json.loads(call(*args)) != {"paragraph_ranges": [
        span("equal", (0, 1), (0, 1), ["Heading\nsubheading"]),
    ]}:
        raise SystemExit("Supported formatting changed the text")
    write("", BLANK)
    if json.loads(call(*args)) != {"paragraph_ranges": [span("add", (0, 0), (0, 1), [""])]}:
        raise SystemExit("An absent paragraph was confused with a blank paragraph")
    punctuation = ('<w:p><w:r><w:t xml:space="preserve"> &#92;&quot;, </w:t>'
                   '<w:br/><w:t xml:space="preserve"> next  </w:t></w:r></w:p>')
    write("", punctuation + BLANK)
    paragraph = " " + chr(92) + '", ' + chr(10) + " next  "
    if json.loads(call(*args)) != {"paragraph_ranges": [
        span("add", (0, 0), (0, 2), [paragraph, ""]),
    ]}:
        raise SystemExit("Exact punctuation, line break or edge whitespace changed")
    write(old, new + "<w:tbl/>")
    call(*args, reject=True)


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    with TemporaryDirectory(prefix="atomloom-docx-paragraph-diff-") as tmp:
        check(Path(sys.argv[1]).resolve(strict=True), Path(tmp))
    print("Offline paragraph revisions: native ordered ranges, blank vs absent and style-only parity.")
