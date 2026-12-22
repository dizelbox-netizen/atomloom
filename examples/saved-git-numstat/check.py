"""Check one genuine git --numstat -z transcript and optional recapture."""
import argparse
import base64
from hashlib import sha256
import json
import runpy
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory

HERE=Path(__file__).resolve().parent
capture=runpy.run_path(str(HERE/"capture.py"))["capture"]
SHA="a103d5f92cc9cd63af43745f16b7824e805721ed893f40f1bc3cd5b19809e995"


def oracle(data):
    if not data:
        return {"changes":[],"added_lines":0,"deleted_lines":0,"binary_files":0}
    assert data.endswith(b"\0")
    fields=data[:-1].split(b"\0")
    records=[]
    offset=0
    while offset<len(fields):
        added,deleted,path=fields[offset].split(b"\t",2)
        offset+=1
        old=None
        if not path:
            old=fields[offset].decode()
            path=fields[offset+1]
            offset+=2
        if added==b"-":
            assert deleted==b"-"
            record={"added_lines":None,"deleted_lines":None,"binary":True}
        else:
            record={"added_lines":int(added),"deleted_lines":int(deleted),"binary":False}
        records.append({**record,"path":path.decode(),"original_path":old})
    return {"changes":records,"added_lines":sum(r["added_lines"] or 0 for r in records),
            "deleted_lines":sum(r["deleted_lines"] or 0 for r in records),
            "binary_files":sum(r["binary"] for r in records)}


def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("cli",type=Path)
    p.add_argument("--git",type=Path)
    opts=p.parse_args()
    cli=opts.cli.resolve(strict=True);flow=HERE/"flow.loom"
    sample=json.loads((HERE/"input.json").read_bytes())
    data=base64.b64decode(sample["data"],validate=True)
    assert sha256(data).hexdigest()==SHA
    if opts.git:
        assert capture(opts.git.resolve(strict=True))==data
    def call(*args,error=None):
        r=subprocess.run([cli,*args],capture_output=True,timeout=10)
        if error:
            assert r.returncode and not r.stdout and json.loads(r.stderr)["code"]==error
            assert b"private-marker" not in r.stderr
            return
        assert r.returncode==0 and not r.stderr,r.stderr
        return r.stdout
    with TemporaryDirectory(prefix="atomloom-numstat-check-") as td:
        port,inp=Path(td)/"flow.json",Path(td)/"input.json"
        port.write_bytes(call("compile-text",flow))
        assert json.loads(call("contract-text",flow))==json.loads(call("contract",port))
        def both(raw,error=None):
            inp.write_text(json.dumps({"data":base64.b64encode(raw).decode("ascii")}),encoding="utf-8")
            a=call("run-text",flow,"--input",inp,error=error)
            b=call("run",port,"--input",inp,error=error)
            assert a==b
            return None if error else json.loads(a)
        got=both(data)
        assert got==oracle(data)==json.loads((HERE/"expected.json").read_bytes())
        assert (got["added_lines"],got["deleted_lines"],got["binary_files"])==(2,1,1)
        assert got["changes"][0]["original_path"]=="legacy\tname.txt" and got["changes"][0]["path"]=="moved\nname.txt"
        assert got["changes"][1]["added_lines"] is got["changes"][1]["deleted_lines"] is None
        assert got["changes"][2]["path"]=="table\tentry\n.txt"
        assert both(b"")==oracle(b"")
        both(data+b"1\t0\tprivate-marker",error="invalid_input")
        both(data+b"-\t0\tprivate-marker\x00",error="invalid_input")
        both(b"0\t0\t\x00private-marker\x00",error="invalid_input")
        both(b"9223372036854775808\t0\tprivate-marker\x00",error="limit")
    print("Saved Git numstat: exact real NUL paths, binary nulls, counts and atomic refusals.")

if __name__=="__main__":
    main()
