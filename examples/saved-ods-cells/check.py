"""Build an optional independent Calc export and test the pinned native flow."""
import argparse
import base64
from hashlib import sha256
import io
import json
import os
from pathlib import Path
import subprocess
import tempfile
from xml.etree import ElementTree as ET
import zipfile

HERE = Path(__file__).resolve().parent
ODS_SHA = "0202af47a2df20582122972fd3d6cb26f2ff489803bd03d606beaacc072f2b73"
FLAT_SHA = "bb611d86105d9a73494a1860a67673d32a1e383a1e483dc9e4fd09ef96aa067d"
PLAN = "fb0f9bf510dcdddea3fd6c729c0ec40d6c080eaa19cf827a4d36118ae64d26aa"
O = "{urn:oasis:names:tc:opendocument:xmlns:office:1.0}"
T = "{urn:oasis:names:tc:opendocument:xmlns:table:1.0}"
P = "{urn:oasis:names:tc:opendocument:xmlns:text:1.0}"

def oracle(raw):
    assert 0 < len(raw) <= 256 << 10
    with zipfile.ZipFile(io.BytesIO(raw)) as z:
        assert z.read("mimetype") == b"application/vnd.oasis.opendocument.spreadsheet"
        assert z.getinfo("content.xml").file_size <= 256 << 10
        root = ET.fromstring(z.read("content.xml"))
    assert root.attrib[O+"version"] in ("1.3","1.4")
    sheets = root.findall(f"./{O}body/{O}spreadsheet/{T}table")
    assert [e.attrib[T+"name"] for e in sheets] == ["Другой лист","Замеры"]
    assert sheets[0].findtext(f".//{P}p") == "DECOY"
    rows = sheets[1].findall(T+"table-row")
    assert [int(r.attrib.get(T+"number-rows-repeated","1")) for r in rows] == [1,1,2,1]
    a,b = rows[1].findall(T+"table-cell"),rows[3].findall(T+"table-cell")
    assert a[0].findtext(P+"p") == "000042" and b[0].findtext(P+"p") == "000081"
    assert a[1].attrib[O+"value-type"] == b[1].attrib[O+"value-type"] == "boolean"
    assert (a[1].attrib[O+"boolean-value"],b[1].attrib[O+"boolean-value"]) == ("false","true")
    assert a[2].attrib[O+"value"] == "0" and O+"value-type" not in a[3].attrib
    assert b[2].attrib[T+"number-columns-repeated"] == "2"

def regenerate(writer, tmp):
    source=tmp/"measurements.fods"
    home,out=tmp/"home",tmp/"local"
    home.mkdir();out.mkdir()
    flat=(HERE/"measurements.fods").read_bytes()
    assert sha256(flat).hexdigest()==FLAT_SHA
    source.write_bytes(flat)
    flags=[writer,"-env:UserInstallation="+(tmp/"profile").as_uri(),"--headless",
           "--nologo","--nodefault","--norestore","--convert-to","ods:calc8","--outdir",out,source]
    env={"HOME":str(home),"TMPDIR":str(tmp),"PATH":os.defpath,
         "XDG_CONFIG_HOME":str(home/"config"),"XDG_CACHE_HOME":str(home/"cache")}
    subprocess.run(flags,check=True,cwd=tmp,env=env,capture_output=True,timeout=40)
    return (out/"measurements.ods").read_bytes()

def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("cli",type=Path)
    parser.add_argument("--writer",type=Path)
    opts=parser.parse_args()
    cli=opts.cli.resolve(strict=True)
    flow=HERE/"flow.loom"
    sample=json.loads((HERE/"input.json").read_bytes())
    raw=base64.b64decode(sample["archive_base64"],validate=True)
    assert sha256(raw).hexdigest()==ODS_SHA
    oracle(raw)
    def call(*args,code=None):
        r=subprocess.run([cli,*args],capture_output=True,timeout=15)
        if code:
            assert r.returncode and not r.stdout and json.loads(r.stderr)["code"]==code
            return
        assert r.returncode==0 and not r.stderr,r.stderr
        return r.stdout

    with tempfile.TemporaryDirectory(prefix="atomloom-saved-ods-") as path:
        tmp=Path(path)
        port,inp=tmp/"flow.json",tmp/"input.json"
        port.write_bytes(call("compile-text",flow))
        assert {json.loads(call("contract-text",flow))["plan_hash"],json.loads(call("contract",port))["plan_hash"]}=={PLAN}
        def both(other,code=None):
            inp.write_text(json.dumps(other),encoding="utf-8")
            text=call("run-text",flow,"--input",inp,code=code)
            native=call("run",port,"--input",inp,code=code)
            assert text==native
            return None if code else json.loads(text)
        got=both(sample)
        assert got==json.loads((HERE/"expected.json").read_bytes())
        want=[("A1","string","Код"),("B1","string","Включён"),("C1","string","Ноль"),("D1","string","Пропуск"),
              ("E1","string","Замер"),("A2","string","000042"),("B2","bool",False),("C2","int64",0),
              ("E2","int64",-35),("A5","string","000081"),("B5","bool",True),("E5","int64",63)]
        assert [(c["address"],c["kind"],c["value"]) for c in got["cells"]]==want
        assert [type(c["value"]) for c in got["cells"]]==[type(item[2]) for item in want]
        assert got["kind_counts"]=={"string":7,"bool":2,"int64":3}
        assert all(c["column"]==ord(c["address"][0])-64 and c["row"]==int(c["address"][1:]) for c in got["cells"])
        assert both({**sample,"columns":2,"rows":2})["cells"]==[c for c in got["cells"] if c["row"]<=2 and c["column"]<=2]
        assert both({**sample,"sheet_name":"Другой лист"})["cells"][0]["value"]=="DECOY"
        both({**sample,"sheet_name":"missing"},code="invalid_input")
        if opts.writer:
            written=regenerate(opts.writer.resolve(strict=True),tmp)
            oracle(written)
            assert both({**sample,"archive_base64":base64.b64encode(written).decode()})==got
    print("Saved Calc ODS: 12 typed cells, true archived booleans, text IDs, sparse positions, named isolation and CLI parity.")

if __name__=="__main__":
    main()
