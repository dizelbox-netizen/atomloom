"""Independent ZIP + ElementTree oracle for the fictional DOCX table profile."""
import argparse
import base64
import hashlib
import io
import json
from pathlib import Path
import subprocess
import tempfile
import xml.etree.ElementTree as ET
import zipfile

HERE = Path(__file__).resolve().parent
W = "{http://schemas.openxmlformats.org/wordprocessingml/2006/main}"
NS = W[1:-1]
CONTENT_TYPES = '''<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
<Default Extension="xml" ContentType="application/xml"/>
<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>
</Types>'''
RELS = '''<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Target="word/document.xml" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument"/>
</Relationships>'''


def doc(body):
    return f'<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="{NS}"><w:body>{body}</w:body></w:document>'


def package(xml):
    stream = io.BytesIO()
    with zipfile.ZipFile(stream, "w") as z:
        for path, content in (
            ("[Content_Types].xml", CONTENT_TYPES),
            ("_rels/.rels", RELS),
            ("word/document.xml", xml),
        ):
            info = zipfile.ZipInfo(path, date_time=(2024, 1, 1, 0, 0, 0))
            info.create_system = 3
            info.external_attr = 0o100644 << 16
            info.compress_type = zipfile.ZIP_STORED
            z.writestr(info, content.encode("utf8"))
    return base64.b64encode(stream.getvalue()).decode("ascii")


def p(text):
    # Fictional literal XML fragment. Inputs used here are controlled test text.
    return "<w:p><w:r><w:t>" + text + "</w:t></w:r></w:p>"


def tc(*paragraphs):
    return '<w:tc><w:tcPr><w:tcW w:type="dxa" w:w="3000"/></w:tcPr>' + "".join(paragraphs) + "</w:tc>"


def tr(*cells):
    return "<w:tr>" + "".join(cells) + "</w:tr>"


def tbl(*rows):
    return ('<w:tbl><w:tblPr><w:tblW w:type="auto" w:w="0"/></w:tblPr>'
            '<w:tblGrid><w:gridCol w:w="3000"/><w:gridCol w:w="3000"/></w:tblGrid>' +
            "".join(rows) + "</w:tbl>")


def fixture(last):
    return doc(
        p("Inventory report — fictional") +
        tbl(tr(tc(p("0007")), tc("<w:p/>")),
            tr(tc('<w:p><w:r><w:t xml:space="preserve"> Отчёт &amp; </w:t><w:tab/><w:t>готов</w:t><w:br/><w:t>строка</w:t></w:r></w:p>',
                  "<w:p/>", p(last)),
               tc(p("stable")))) +
        p("Outside table (not a cell)") + "<w:sectPr/>"
    )


def cells(wire):
    with zipfile.ZipFile(io.BytesIO(base64.b64decode(wire, validate=True))) as z:
        assert z.testzip() is None
        root = ET.fromstring(z.read("word/document.xml"))
    body = root.find(W + "body")
    assert body is not None
    out = []
    for t, table in enumerate(body.findall(W + "tbl")):
        for r, row in enumerate(table.findall(W + "tr")):
            for c, cell in enumerate(row.findall(W + "tc")):
                paragraphs = []
                for paragraph in cell.findall(W + "p"):
                    text = []
                    for run in paragraph.findall(W + "r"):
                        for part in run:
                            if part.tag == W + "t":
                                text.append(part.text or "")
                            elif part.tag == W + "tab":
                                text.append("\t")
                            elif part.tag in (W + "br", W + "cr"):
                                text.append("\n")
                    paragraphs.append("".join(text))
                out.append(dict(id=f"{t}:{r}:{c}", table=t, row=r, column=c,
                                paragraphs=paragraphs, text="\n".join(paragraphs)))
    return out


def expected(before, after):
    b, a = cells(before), cells(after)
    bi, ai = {r["id"]: r for r in b}, {r["id"]: r for r in a}
    return dict(before=b, after=a, changes=[
        {"id": k, "before": bi.get(k), "after": ai.get(k)}
        for k in sorted(bi.keys() | ai.keys()) if bi.get(k) != ai.get(k)])


def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("cli",type=Path)
    parser.add_argument("--expected-cli-sha256",required=True)
    args=parser.parse_args()
    cli=args.cli.resolve(strict=True)
    assert hashlib.sha256(cli.read_bytes()).hexdigest()==args.expected_cli_sha256

    def invoke(*argv):
        return subprocess.run([str(cli),*map(str,argv)],capture_output=True,timeout=15,check=False)

    compiled=invoke("compile-text",HERE/"flow.loom")
    assert compiled.returncode==0 and not compiled.stderr
    assert json.loads(compiled.stdout)==json.loads((HERE/"flow.loom.json").read_text())
    with tempfile.TemporaryDirectory(prefix="al-docx-table-") as tmp:
        path=Path(tmp)/"input.json"
        def both(before,after,reject=False):
            path.write_text(json.dumps({"before":before,"after":after}))
            a=invoke("run-text",HERE/"flow.loom","--input",path)
            b=invoke("run",HERE/"flow.loom.json","--input",path)
            if reject:
                assert a.returncode and b.returncode and not a.stdout and not b.stdout
            else:
                assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr
                assert a.stdout==b.stdout and json.loads(a.stdout)==expected(before,after)
        sample=json.loads((HERE/"input.json").read_text())
        before,after=sample["before"],sample["after"]
        assert before==package(fixture("old")) and after==package(fixture("new"))
        got=expected(before,after)
        assert got==json.loads((HERE/"expected.json").read_text())
        assert got["before"][0]["text"]=="0007" and got["before"][1]["paragraphs"]==[""]
        assert got["before"][2]["paragraphs"]==[" Отчёт & \tготов\nстрока","","old"]
        assert [x["id"] for x in got["changes"]]==["0:1:0"]
        both(before,after);both(before,before)
        # Direct ordinal comparison, not semantic identity: reordered rows change
        # affected positional cells even if labels/text are identical as a set.
        reordered=package(doc(tbl(tr(tc(p("B")),tc(p("2"))),tr(tc(p("A")),tc(p("1"))))))
        original=package(doc(tbl(tr(tc(p("A")),tc(p("1"))),tr(tc(p("B")),tc(p("2"))))))
        both(original,reordered)
        assert len(expected(original,reordered)["changes"])==4
        empty=package(doc(p("No table")))
        both(empty,after)
        # A legal default namespace plus prefix alias and explicit correct xml binding.
        alias = package(f'<document xmlns="{NS}" xmlns:v="{NS}" xmlns:xml="http://www.w3.org/XML/1998/namespace">'
                        '<body><v:tbl><v:tr><v:tc xmlns=""><v:p><v:r><v:t xml:space="preserve"> X </v:t>'
                        '</v:r></v:p></v:tc></v:tr></v:tbl></body></document>')
        both(alias,alias)
        for bad_binding in ('xmlns:xml="urn:bad"', 'xmlns:xmlns="urn:bad"', 'xmlns:q=""',
                            'xmlns:q="http://www.w3.org/XML/1998/namespace"',
                            'xmlns="http://www.w3.org/XML/1998/namespace"',
                            'xmlns:q="http://www.w3.org/2000/xmlns/"', 'xmlns:q="xmlns"'):
            bad_xml = fixture("new").replace("<w:document ", "<w:document "+bad_binding+" ",1)
            both(before,package(bad_xml),reject=True)
        for attrs in ('xmlns:q="xmlns" q:forbidden="hidden"',
                      'q:forbidden="hidden" xmlns:q="xmlns"',
                      'xmlns:q="xml" q:forbidden="hidden"',
                      'q:xmlns="hidden"', 'xmlns:q="" q:xmlns="hidden"'):
            bad_xml=fixture("new").replace("<w:tc>", "<w:tc "+attrs+">",1)
            both(before,package(bad_xml),reject=True)
        for invalid in (
            doc(tbl(tr('<w:tc><w:tcPr><w:gridSpan w:val="2"/></w:tcPr><w:p/></w:tc>'))),
            doc(tbl(tr('<w:tc><w:tcPr><w:vMerge/></w:tcPr><w:p/></w:tc>',tc(p("x"))))),
            doc(tbl(tr(tc(p("a")),tc(p("b"))),tr(tc(p("ragged"))))),
            doc(tbl(tr(tc(tbl(tr(tc(p("nested")),tc(p("nested"))))),tc(p("x"))))),
            doc(tbl(tr(tc('<w:p><w:ins><w:r><w:t>revision</w:t></w:r></w:ins></w:p>'),tc(p("x"))))),
            doc(tbl(tr(tc('<w:p><w:r><w:instrText>field</w:instrText></w:r></w:p>'),tc(p("x"))))),
            doc(tbl(tr(tc('<w:p><w:r><w:t><x xmlns="urn:foreign">bad</x></w:t></w:r></w:p>'),tc(p("x"))))),
            doc(tbl(tr('<w:tc><w:tcPr><w:tcW w:w="1" w:w="2" w:type="dxa"/></w:tcPr><w:p/></w:tc>',tc(p("x"))))),
            doc(tbl(tr(tc(p("a")),tc(p("b")))))[:-5],
        ):
            both(before,package(invalid),reject=True)
    print("PASS exact independent DOCX ZIP/XML table reconciliation, blank/leading-zero/multiline, ordinal reorder and 21 no-output refusals, both DSL forms.")


if __name__=="__main__":
    main()
