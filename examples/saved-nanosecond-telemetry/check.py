"""Check actual SQLite time export using independent integer day arithmetic."""
import argparse
import csv
from datetime import datetime, timedelta
from hashlib import sha256
import io
import json
from pathlib import Path
import re
import subprocess
from tempfile import TemporaryDirectory

HERE=Path(__file__).resolve().parent
CSV_SHA="e1c94d1ade25eaba68db103c726cdcde25aeb000d74dc346c38d0d0eeabb6c3b"
EPOCH=datetime(1970,1,1)
PATTERN=re.compile(r"(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2})(?:\.(\d{1,9}))?(Z|[+-]\d\d:\d\d)")


def oracle(text):
    rows=[]
    for raw in csv.DictReader(io.StringIO(text,newline="")):
        wall,fraction,zone=PATTERN.fullmatch(raw["recorded"]).groups()
        value=datetime.fromisoformat(wall)
        if zone!="Z":
            minutes=60*int(zone[1:3])+int(zone[4:])
            value-=timedelta(minutes=minutes if zone[0]=="+" else -minutes)
        dt=value-EPOCH
        sec=dt.days*86400+dt.seconds
        ns=int((fraction or "").ljust(9,"0"))
        canonical_fraction=(fraction or "").rstrip("0")
        utc=value.isoformat(timespec="seconds")+("."+canonical_fraction if canonical_fraction else "")+"Z"
        rows.append({"id":raw["id"],"seconds":sec,"nanoseconds":ns,"utc":utc})
    rows.sort(key=lambda x:(x["seconds"],x["nanoseconds"]))
    return {"ordered":rows}


def source_rows(text):
    return list(csv.DictReader(io.StringIO(text,newline="")))


def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("cli",type=Path)
    p.add_argument("--sqlite",type=Path)
    a=p.parse_args()
    cli=a.cli.resolve(strict=True)
    source=HERE/"flow.loom"
    raw=json.loads((HERE/"input.json").read_bytes())["csv"]
    assert sha256(raw.encode()).hexdigest()==CSV_SHA
    if a.sqlite:
        made=subprocess.run([a.sqlite.resolve(strict=True),":memory:"],input=(HERE/"telemetry.sql").read_bytes(),
                            capture_output=True,timeout=10,check=True)
        assert not made.stderr and source_rows(made.stdout.decode())==source_rows(raw)

    def call(*args,error=None):
        result=subprocess.run([cli,*args],capture_output=True,timeout=10)
        if error:
            assert result.returncode and not result.stdout and json.loads(result.stderr)["code"]==error
            assert b"private-marker" not in result.stderr
            return
        assert result.returncode==0 and not result.stderr,result.stderr
        return result.stdout

    with TemporaryDirectory(prefix="atomloom-saved-nsec-") as td:
        port,inp=Path(td)/"flow.json",Path(td)/"input.json"
        port.write_bytes(call("compile-text",source))
        assert json.loads(call("contract-text",source))==json.loads(call("contract",port))

        def both(text,error=None):
            inp.write_text(json.dumps({"csv":text}),encoding="utf-8")
            p=call("run",port,"--input",inp,error=error)
            a=call("run-text",source,"--input",inp,error=error)
            assert p==a
            return None if error else json.loads(p)
        got=both(raw)
        assert got==oracle(raw)==json.loads((HERE/"expected.json").read_bytes())
        assert [(x["id"],x["seconds"],x["nanoseconds"]) for x in got["ordered"]]==[
            ("before",-1,999999999),("epoch",0,0),("one-ns",0,1),("upper",0,999999999),("after",1,0)]
        offset="id,recorded\nA,1970-01-01T05:30:00.000000001+05:30\nB,1969-12-31T19:00:00-05:00\n"
        assert both(offset)==oracle(offset)
        for invalid in ("1970-01-01T00:00:00-00:00","2016-12-31T23:59:60Z","0001-01-01T00:00:00+00:01",
                        "9999-12-31T23:59:59-00:01","private-marker","1970-01-01T00:00:00.1234567890Z"):
            both(raw+"invalid,"+invalid+"\r\n",error="invalid_input")
        both(raw+"long,1970-01-01T00:00:00.1234567890+01:00\r\n",error="limit")
    print("Saved SQLite telemetry: exact UTC/nanosecond ordering and refusals; text and portable agree.")

if __name__=="__main__":
    main()
