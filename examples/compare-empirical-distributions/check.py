"""Independent Fraction oracle, both actual native formula forms."""
import argparse
from collections import Counter
from fractions import Fraction as F
import hashlib
import json
from pathlib import Path
import random
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent
MIN, MAX = -(1 << 63), (1 << 63)-1

def ratio(v):
    return {"numerator": str(v.numerator), "denominator": str(v.denominator)}

def numeric(a,b):
    ticks = sorted(set(a+b))
    gaps = [abs(F(sum(i<=x for i in a),len(a))-F(sum(i<=x for i in b),len(b))) for x in ticks]
    gap = max(gaps)
    area = sum((gaps[i]*(ticks[i+1]-ticks[i]) for i in range(len(ticks)-1)),F(0))
    return {"left_count":len(a),"right_count":len(b),"max_cdf_gap":ratio(gap),
            "first_max_tick":ticks[gaps.index(gap)] if gap else None,"wasserstein_1":ratio(area)}

def categorical(a,b):
    ca,cb=Counter(a),Counter(b)
    keys=sorted(ca.keys()|cb.keys(),key=lambda x:x.encode("utf-8"))
    rows=[]
    total=F(0)
    for k in keys:
        d=F(cb[k],len(b))-F(ca[k],len(a))
        total+=abs(d)
        rows.append({"category":k,"left_count":ca[k],"right_count":cb[k],"right_minus_left":ratio(d)})
    return {"left_count":len(a),"right_count":len(b),"total_variation":ratio(total/2),"categories":rows}

def oracle(d):
    return {"numeric":numeric(d["left_values"],d["right_values"]),
            "categorical":categorical(d["left_categories"],d["right_categories"])}

def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("cli",type=Path)
    p.add_argument("--expected-cli-sha256",required=True)
    args=p.parse_args()
    cli=args.cli.resolve(strict=True)
    assert hashlib.sha256(cli.read_bytes()).hexdigest()==args.expected_cli_sha256
    def call(*argv):
        return subprocess.run([str(cli),*map(str,argv)],capture_output=True,timeout=20)
    compiled=call("compile-text",HERE/"flow.loom")
    assert compiled.returncode==0 and not compiled.stderr
    assert json.loads(compiled.stdout)==json.loads((HERE/"flow.loom.json").read_bytes())
    fixture=json.loads((HERE/"input.json").read_bytes())
    assert oracle(fixture)==json.loads((HERE/"expected.json").read_bytes())
    good,bad=0,0
    with tempfile.TemporaryDirectory(prefix="distribution-compare-") as tmp:
        path=Path(tmp)/"input.json"
        def check(d, reject=False, raw=None):
            nonlocal good,bad
            path.write_text(raw if raw is not None else json.dumps(d,ensure_ascii=True),encoding="utf-8")
            a=call("run-text",HERE/"flow.loom","--input",path)
            b=call("run",HERE/"flow.loom.json","--input",path)
            if reject:
                assert a.returncode!=0 and b.returncode!=0 and not a.stdout and not b.stdout
                assert a.stderr==b.stderr
                bad+=1
            else:
                assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr
                assert a.stdout==b.stdout and json.loads(a.stdout)==oracle(d)
                good+=1
        check(fixture)
        check(dict(fixture,left_values=[MIN],right_values=[MAX]))
        check(dict(fixture,left_values=[MIN,MAX],right_values=[MAX,MIN,MIN,MAX],left_categories=["same"],right_categories=["same","same"]))
        # Equal maxima at ticks 0 and 2: the earlier tick must win,
        # including when the sample sides are swapped.
        tied=dict(fixture,left_values=[2,0],right_values=[3,1],
                  left_categories=["🚀","🚀","a"],right_categories=["a","b"])
        check(tied)
        swapped=dict(left_values=tied["right_values"],right_values=tied["left_values"],
                     left_categories=tied["right_categories"],right_categories=tied["left_categories"])
        check(swapped)
        first,second=oracle(tied),oracle(swapped)
        assert first["numeric"]["first_max_tick"]==second["numeric"]["first_max_tick"]==0
        assert first["numeric"]["max_cdf_gap"]==second["numeric"]["max_cdf_gap"]
        assert first["numeric"]["wasserstein_1"]==second["numeric"]["wasserstein_1"]
        assert first["categorical"]["total_variation"]==second["categorical"]["total_variation"]
        for a,b in zip(first["categorical"]["categories"],second["categorical"]["categories"]):
            assert (a["category"],a["left_count"],a["right_count"])==(b["category"],b["right_count"],b["left_count"])
            assert F(int(a["right_minus_left"]["numerator"]),int(a["right_minus_left"]["denominator"]))==-F(int(b["right_minus_left"]["numerator"]),int(b["right_minus_left"]["denominator"]))
        check(dict(fixture,left_values=[MAX],right_values=[MIN]))
        # json.dumps(ensure_ascii=True) transports valid supplementary
        # characters as paired escapes, and lone surrogates as invalid escapes.
        check(dict(fixture,left_categories=["🚀"],right_categories=["🚀"]))
        check(dict(fixture,left_categories=["\ud83d"]),True)
        check(dict(fixture,right_categories=["\ude80"]),True)
        check(dict(fixture,right_categories=["\ufffd"]),True)
        rng=random.Random(9652)
        cats=["a","A","а","a\u0301","á","☆","😀","a\x00","a\n"," \""]
        for _ in range(30):
            scores=[MIN,MAX,-3,-2,0,1,8,9]
            d=dict(left_values=rng.choices(scores,k=rng.randrange(1,13)),
                right_values=rng.choices(scores,k=rng.randrange(1,13)),
                left_categories=rng.choices(cats,k=rng.randrange(1,13)),
                right_categories=rng.choices(cats,k=rng.randrange(1,13)))
            check(d)
            for v in d.values(): rng.shuffle(v)
            check(d)
        for key in fixture:
            for value in ([],None,True,{}):
                check(dict(fixture,**{key:value}),True)
        for v in ("","\ufffd","a"*129,7): check(dict(fixture,left_categories=[v]),True)
        for v in ("7",0.5): check(dict(fixture,left_values=[v]),True)
        raw=json.dumps(dict(fixture,left_values=[7])).replace('"left_values": [7]','"left_values": [7e0]')
        check(None,True,raw)
    print(f"PASS {good} exact and {bad} refusal cases, both native DSL forms")

if __name__=="__main__":
    main()
