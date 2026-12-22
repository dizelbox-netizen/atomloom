"""Check the saved SQLite CSV using independent exact risk-set recomputation."""
import argparse
import csv
from fractions import Fraction
from hashlib import sha256
import io
import json
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
PLAN = "7fa3382d37e3848f8141bf18c0a237add210f129365554286825d51f8491bf8b"
CSV_SHA = "1d6b38422e1fe2f2602739fb20c4f67529e6d6be7e759a44445aa475a9d66461"


def oracle(rows):
    survival = Fraction(1)
    out = []
    for tick in sorted({x[1] for x in rows}):
        # Resolve each risk set afresh from all observed terminal positions.
        at_risk = sum(x[1] >= tick for x in rows)
        events = sum(x[1] == tick and x[2] for x in rows)
        censored = sum(x[1] == tick and not x[2] for x in rows)
        survival *= Fraction(at_risk-events, at_risk)
        out.append({"tick":tick,"at_risk":at_risk,"events":events,"censored":censored,
                    "survival_num":str(survival.numerator),"survival_den":str(survival.denominator)})
    return {"estimates":out}


def source_rows(csv_text):
    return [(x["id"],int(x["tick"]),{"true":True,"false":False}[x["event"]])
            for x in csv.DictReader(io.StringIO(csv_text,newline=""))]


def csv_body(rows):
    sink=io.StringIO(newline="")
    w=csv.writer(sink)
    w.writerow(("id","tick","event"))
    w.writerows((name,tick,"true" if bool(event) else "false") for name,tick,event in rows)
    return sink.getvalue()


def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("cli",type=Path)
    p.add_argument("--sqlite",type=Path)
    a=p.parse_args()
    cli=a.cli.resolve(strict=True)
    flow=HERE/"flow.loom"
    raw=json.loads((HERE/"input.json").read_bytes())["csv"]
    assert sha256(raw.encode()).hexdigest()==CSV_SHA
    if a.sqlite:
        actual=subprocess.run([a.sqlite.resolve(strict=True),":memory:"],input=(HERE/"experiments.sql").read_bytes(),
                              capture_output=True,timeout=10,check=True)
        assert not actual.stderr
        assert source_rows(actual.stdout.decode())==source_rows(raw)
    def call(*args,error=None):
        result=subprocess.run([cli,*args],capture_output=True,timeout=10)
        if error:
            assert result.returncode != 0 and not result.stdout and json.loads(result.stderr)["code"] == error
            assert b"private-cohort-marker" not in result.stderr
            return
        assert result.returncode==0 and not result.stderr,result.stderr
        return result.stdout
    with TemporaryDirectory(prefix="atomloom-saved-equipment-") as td:
        port,inp=Path(td)/"flow.json",Path(td)/"input.json"
        port.write_bytes(call("compile-text",flow))
        assert {json.loads(call(action,p))["plan_hash"] for action,p in
                (("contract-text",flow),("contract",port))} == {PLAN}
        def both(text,error=None):
            inp.write_text(json.dumps({"csv":text}),encoding="utf-8")
            native=call("run",port,"--input",inp,error=error)
            authored=call("run-text",flow,"--input",inp,error=error)
            assert native==authored
            return None if error else json.loads(native)
        assert both(raw)==oracle(source_rows(raw))==json.loads((HERE/"expected.json").read_bytes())
        for rows in [
            [],[("a",1,False),("b",1,False)],
            [("fail",0,True),("censor",0,False),("later",2**53+1,True),("latest",2**63-1,False)],
            [("earlier",0,False),("last",2**63-1,True)],
            [(f"p{i}",i*7,i%3==0) for i in reversed(range(256))],
        ]:
            assert both(csv_body(rows))==oracle(rows)
        both(csv_body([("duplicate",0,False),("duplicate",1,True)]),error="invalid_input")
        both(csv_body([("private-cohort-marker",-1,True)]),error="invalid_input")
        both(csv_body([(f"x{i}",i,True) for i in range(257)]),error="limit")
    print("Saved SQLite equipment runs: risk-set recomputation/Fraction match both native formula formats.")

if __name__=="__main__":
    main()
