"""Independent physical OOXML witness; requires a candidate stock AtomLoom."""
from base64 import b64decode, b64encode
from copy import deepcopy
from io import BytesIO
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
from xml.etree import ElementTree as ET
from zipfile import ZipFile

HERE = Path(__file__).resolve().parent
MAIN = "{http://schemas.openxmlformats.org/spreadsheetml/2006/main}"
REL = "{http://schemas.openxmlformats.org/package/2006/relationships}"
SPACE = "{http://www.w3.org/XML/1998/namespace}space"
MEMBERS = ["[Content_Types].xml", "_rels/.rels", "xl/workbook.xml",
           "xl/_rels/workbook.xml.rels", "xl/worksheets/sheet1.xml"]


def workbook(encoded):
    raw = b64decode(encoded, validate=True)
    assert b64encode(raw).decode() == encoded
    with ZipFile(BytesIO(raw)) as z:
        assert z.namelist() == MEMBERS and z.testzip() is None
        parts = {name: ET.fromstring(z.read(name)) for name in MEMBERS}
    for name in ("_rels/.rels", "xl/_rels/workbook.xml.rels"):
        links = list(parts[name])
        assert len(links) == 1 and links[0].tag == REL+"Relationship"
        assert "TargetMode" not in links[0].attrib
        assert links[0].get("Target") == {"_rels/.rels": "xl/workbook.xml",
                                        "xl/_rels/workbook.xml.rels": "worksheets/sheet1.xml"}[name]
    assert parts["xl/workbook.xml"].find(".//"+MAIN+"sheet").get("name") == "Сверка"
    table = parts["xl/worksheets/sheet1.xml"]
    assert [child.tag for child in table] == [MAIN+"sheetData"]
    rows = list(table[0])
    assert [r.attrib for r in rows] == [{"r": str(n)} for n in range(1, 6)]
    result = {}
    for row in rows:
        for cell in row:
            address, kind = (cell.attrib[k] for k in ("r","t"))
            assert cell.tag == MAIN+"c" and set(cell.attrib) == {"r","t"} and address not in result
            assert len(cell) == 1
            if kind == "inlineStr":
                assert cell[0].tag == MAIN+"is" and len(cell[0]) == 1
                t = cell[0][0]
                assert t.tag == MAIN+"t" and t.attrib == {SPACE:"preserve"} and not len(t)
                value = t.text or ""
            else:
                v = cell[0]
                assert kind in ("n","b") and v.tag == MAIN+"v" and not v.attrib and not len(v)
                if kind == "b":
                    assert v.text in ("0","1")
                    value = v.text == "1"
                else:
                    value = int(v.text)
                    assert str(value) == v.text
            result[address] = (kind,value)
    return result


def verify(binary, old_binary, scratch):
    flow, sample = HERE/"flow.loom", HERE/"input.json"
    source, input_text = flow.read_bytes().decode(), sample.read_bytes().decode()
    assert json.loads((HERE/"workspace.json").read_bytes()) == dict(
        format="atomloom.studio.workspace",version=1,formula=source,inputs=input_text)
    data = json.loads(input_text)
    portable, stdin, legacy = (scratch/n for n in ("portable.json","input.json","legacy.loom"))

    def cli(*args, denied=False, exe=binary):
        p = subprocess.run([exe,*args],cwd=scratch,stdin=subprocess.DEVNULL,
                           capture_output=True,timeout=20)
        if denied:
            assert p.returncode == 1 and not p.stdout, "denial must return no workbook"
        else:
            assert p.returncode == 0 and not p.stderr, "offline AtomLoom failed"
        return p.stdout

    portable.write_bytes(cli("compile-text",flow))

    def run(payload, denied=False):
        stdin.write_text(json.dumps(payload),encoding="utf8")
        t = cli("run-text",flow,"--input",stdin,denied=denied)
        p = cli("run",portable,"--input",stdin,denied=denied)
        assert t == p
        if not denied:
            result = json.loads(t)
            assert set(result) == {"xlsx"}
            return result["xlsx"]

    f = run(data)
    assert run(data) == f
    assert workbook(f) == {
        "A1":("inlineStr","code"), "B1":("inlineStr","qty"),
        "C1":("inlineStr","ready"), "D1":("inlineStr","note"),
        "A2":("inlineStr","0007"), "B2":("n",0), "C2":("b",False), "D2":("inlineStr",""),
        "A3":("inlineStr","=1+2"), "B3":("n",999999999999999), "C3":("b",True),
        "D3":("inlineStr"," Ю\n& "), "A4":("inlineStr","0008"), "B4":("n",-999999999999999),
    }
    for field, value in (("qty",10**15),("qty",-10**15),("qty",False),("ready",0),("note","_x0041_")):
        bad = deepcopy(data)
        bad["rows"][-1][field] = value
        run(bad,denied=True)
    bad = deepcopy(data)
    del bad["rows"][-1]["note"]
    bad["rows"][-1]["extra"] = None
    run(bad,denied=True)
    run(dict(data,columns=[*data["columns"],data["columns"][0]]),denied=True)
    run(dict(data,columns=[dict(data["columns"][0],kind="null"),*data["columns"][1:]]),denied=True)

    text_rows = [{"code":"0007"},{"code":"=1+2"},{"code":""},{"code":None}]
    typed = run(dict(sheet=data["sheet"],columns=[data["columns"][0]],rows=text_rows))
    legacy.write_text(source.replace("columns:records","columns:array")
                            .replace("encode_xlsx_typed","encode_xlsx_text"),encoding="utf8")
    stdin.write_text(json.dumps(dict(sheet=data["sheet"],columns=["code"],rows=text_rows)),encoding="utf8")
    old = cli("run-text",legacy,"--input",stdin)
    assert json.loads(old) == {"xlsx":typed}
    if old_binary is not None:
        assert cli("run-text",legacy,"--input",stdin,exe=old_binary) == old


if __name__ == "__main__":
    if len(sys.argv) not in (2,3) or any(not Path(a).is_absolute() for a in sys.argv[1:]):
        raise SystemExit("usage: check.py /absolute/candidate/atomloom [/absolute/legacy/atomloom]")
    with TemporaryDirectory(prefix="atomloom-typed-xlsx-") as directory:
        verify(Path(sys.argv[1]),Path(sys.argv[2]) if len(sys.argv)==3 else None,Path(directory))
    print("Typed XLSX: exact OOXML ZIP, native text/portable parity, shared text byte parity, eight dual refusals.")
