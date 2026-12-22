"""Check saved classification pairs using an independent Counter/Fraction oracle."""
import argparse
from collections import Counter
import csv
from fractions import Fraction
from hashlib import sha256
import io
import json
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory

HERE=Path(__file__).resolve().parent
CSV_SHA="e7ccb8429f28f36a0b0dd93b92c5c01ee3a97a3330804ecccb98719244f406d6"
PLAN="5111f198d127f6755ed1d77c7ac283251021749f51bd8a055e5231fd781da1bd"
EXPORT='(["actual","predicted"] | @csv), (.[] | [.actual,.predicted] | @csv)'


def oracle(text, classes):
    rows=list(csv.DictReader(io.StringIO(text,newline="")))
    pairs=Counter((r["actual"],r["predicted"]) for r in rows)
    support=Counter(r["actual"] for r in rows)
    predicted=Counter(r["predicted"] for r in rows)
    def ratio(a,b):
        if not b:
            return None
        exact=Fraction(a,b)
        return {"numerator":exact.numerator,"denominator":exact.denominator}
    return {"report":{
        "total":len(rows),"correct":sum(r["actual"]==r["predicted"] for r in rows),
        "cells":[{"actual":a,"predicted":p,"count":pairs[a,p]} for a in classes for p in classes],
        "per_class":[{"class":c,"support":support[c],"predicted":predicted[c],"true_positive":pairs[c,c],
            "false_positive":predicted[c]-pairs[c,c],"false_negative":support[c]-pairs[c,c],
            "precision":ratio(pairs[c,c],predicted[c]),"recall":ratio(pairs[c,c],support[c])} for c in classes],
    }}


def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("cli",type=Path)
    p.add_argument("--jq",type=Path)
    a=p.parse_args(); cli=a.cli.resolve(strict=True); flow=HERE/"flow.loom"
    sample=json.loads((HERE/"input.json").read_bytes())
    text,classes=sample["csv"],sample["classes"]
    assert sha256(text.encode()).hexdigest()==CSV_SHA
    if a.jq:
        exact=subprocess.check_output([a.jq.resolve(strict=True),"-r",EXPORT,HERE/"trials.json"],timeout=10)
        assert exact==text.encode()
    def call(*args,error=None):
        r=subprocess.run([cli,*args],capture_output=True,timeout=10)
        if error:
            assert r.returncode and not r.stdout and json.loads(r.stderr)["code"]==error
            assert b"private-marker" not in r.stderr
            return
        assert r.returncode==0 and not r.stderr,r.stderr
        return r.stdout
    with TemporaryDirectory(prefix="atomloom-confusion-") as td:
        port,inp=Path(td)/"flow.json",Path(td)/"input.json"
        port.write_bytes(call("compile-text",flow))
        assert {json.loads(call(mode,f))["plan_hash"] for mode,f in
                (("contract-text",flow),("contract",port))}=={PLAN}
        def both(inputs,error=None):
            inp.write_text(json.dumps(inputs),encoding="utf-8")
            left=call("run-text",flow,"--input",inp,error=error)
            right=call("run",port,"--input",inp,error=error)
            assert left==right
            return None if error else json.loads(left)
        got=both(sample)
        assert got==oracle(text,classes)==json.loads((HERE/"expected.json").read_bytes())
        report=got["report"]
        assert report["total"]==8 and report["correct"]==3 and len(report["cells"])==25
        a,b,c,d,e=report["per_class"]
        assert a["precision"] is None and a["recall"]=={"numerator":0,"denominator":1}
        assert b["precision"]=={"numerator":0,"denominator":1} and b["recall"] is None
        assert e["precision"] is e["recall"] is None
        rotated=classes[2:]+classes[:2]
        assert both({**sample,"classes":rotated})==oracle(text,rotated)
        assert both({**sample,"csv":"actual,predicted\n"})==oracle("actual,predicted\n",classes)
        both({**sample,"csv":text+"normal,private-marker\n"},error="invalid_input")
        both({**sample,"classes":classes+[classes[0]]},error="invalid_input")
        both({**sample,"classes":[f"x-{i}" for i in range(17)]},error="limit")
        both({**sample,"csv":"actual,predicted\n"+"normal,normal\n"*4097},error="limit")
    print("Saved jq classification labels: exact full matrix, reduced rates, zero/null and atomic failures match both formats.")

if __name__=="__main__":
    main()
