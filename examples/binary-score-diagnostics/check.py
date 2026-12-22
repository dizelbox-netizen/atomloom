"""Independent brute-force exact synthetic binary score witness."""
from fractions import Fraction
import json
from pathlib import Path
import random
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE=Path(__file__).resolve().parent
MAX=2**63-1
MIN=-MAX-1


def row(score,actual):
    return dict(score=score,actual=actual)


MAIN=[row(0,False),row(MIN,False),row(MAX,True),row(0,True)]


def oracle(rows):
    positives=[r["score"] for r in rows if r["actual"]]
    negatives=[r["score"] for r in rows if not r["actual"]]
    p,n=len(positives),len(negatives)
    thresholds=sorted(set(positives+negatives),reverse=True)
    curve=[]
    for t in thresholds:
        tp=sum(s>=t for s in positives)
        fp=sum(s>=t for s in negatives)
        curve.append(dict(threshold=t,true_positive=tp,false_positive=fp,
                          true_negative=n-fp,false_negative=p-tp))
    wins=sum(a>b for a in positives for b in negatives)
    ties=sum(a==b for a in positives for b in negatives)
    losses=sum(a<b for a in positives for b in negatives)
    assert wins+ties+losses==p*n
    auc=Fraction(2*wins+ties,2*p*n) if p and n else None
    return dict(curve=curve,ranking=dict(positives=p,negatives=n,concordant_pairs=wins,tied_pairs=ties,
        discordant_pairs=losses,auc=None if auc is None else dict(numerator=auc.numerator,denominator=auc.denominator)))


def verify(binary,scratch):
    flow=HERE/"flow.loom"
    portable,inp=scratch/"portable.json",scratch/"input.json"

    def cli(*args,denied=False):
        p=subprocess.run([binary,*args],cwd=scratch,stdin=subprocess.DEVNULL,capture_output=True,timeout=20)
        if denied:
            assert p.returncode==1 and not p.stdout,"refusal must not leak partial output"
        else:
            assert p.returncode==0 and not p.stderr,"unexpected native result"
        return p.stdout

    portable.write_bytes(cli("compile-text",flow))
    data=(HERE/"input.json").read_bytes().decode()
    assert json.loads(data)=={"rows":MAIN}
    assert oracle(MAIN)==json.loads((HERE/"expected.json").read_bytes())
    assert json.loads((HERE/"workspace.json").read_bytes())==dict(format="atomloom.studio.workspace",
        version=1,formula=flow.read_bytes().decode(),inputs=data)

    def run(rows,denied=False):
        inp.write_text(json.dumps(dict(rows=rows)),encoding="utf8")
        a=cli("run-text",flow,"--input",inp,denied=denied)
        b=cli("run",portable,"--input",inp,denied=denied)
        assert a==b
        if not denied:
            assert json.loads(a)==oracle(rows)

    rng=random.Random(8027)
    generated=[[row(rng.randrange(-4,5),bool(rng.randrange(2))) for _ in range(n)] for n in (7,11,20,45)]
    for rows in (MAIN,list(reversed(MAIN)),[],[row(0,False)],[row(0,True)],
                 [row(1,True),row(1,False)],[row(0,True),row(1,False)],
                 [row(1,True),row(0,False)], [row(i%6,i%2==0) for i in range(1024)],*generated):
        run(rows)
    for bad in (row("x",True),row(1,0),row(True,False),dict(row(1,True),extra=0),
                {"score":1},{"score":None,"actual":True}):
        run([*MAIN,bad],denied=True)
    run([row(0,True)]*1025,denied=True)


if __name__=="__main__":
    if sys.argv[1:]==["--oracle-only"]:
        a=oracle(MAIN)
        assert a==json.loads((HERE/"expected.json").read_bytes())
        assert a["ranking"]==dict(positives=2,negatives=2,tied_pairs=1,concordant_pairs=3,
                                  discordant_pairs=0,auc=dict(numerator=7,denominator=8))
        assert oracle([])["ranking"]["auc"] is None
        assert oracle([row(1,True),row(1,False)])["ranking"]["auc"]==dict(numerator=1,denominator=2)
        print("Independent threshold and Cartesian-pair oracle verified.")
    else:
        if len(sys.argv)!=2 or not Path(sys.argv[1]).is_absolute():
            raise SystemExit("usage: check.py /absolute/path/to/atomloom")
        with TemporaryDirectory(prefix="atomloom-binary-score-") as directory:
            verify(Path(sys.argv[1]),Path(directory))
        print("Binary score diagnostics: 13 exact text/portable cases and 7 dual no-output controls.")
