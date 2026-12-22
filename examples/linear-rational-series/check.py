"""Independent exact interpolation and line-antiderivative oracle."""
from fractions import Fraction
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE=Path(__file__).resolve().parent
MAX=2**63-1
MIN=-MAX-1


def row(at,value):
    return dict(at=at,value=value)


MAIN=dict(samples=[row(0,-2),row(3,1),row(4,7),row(12,9)],
          times=[0,1,5,4,12,-1,1],start=0,end=1,max_gap=3)


def wire(r):
    return dict(numerator=str(r.numerator),denominator=str(r.denominator))


def oracle(samples,times,start,end,max_gap):
    observed={r["at"]:r["value"] for r in samples}
    segments=list(zip(samples,samples[1:]))
    out=[]
    for t in times:
        result=None
        if t in observed:
            status="observed"
            result=wire(Fraction(observed[t]))
        else:
            status="outside"
            for a,b in segments:
                left,right=a["at"],b["at"]
                if left<t<right:
                    if right-left>max_gap:
                        status="gap"
                    else:
                        status="interpolated"
                        slope=Fraction(b["value"]-a["value"],right-left)
                        result=wire(a["value"]+slope*(t-left))
                    break
        out.append(dict(at=t,status=status,value=result))
    report=dict(start=start,end=end,status="outside",integral=None)
    if samples[0]["at"]<=start and end<=samples[-1]["at"]:
        area=Fraction(0)
        for a,b in segments:
            lo,hi=max(start,a["at"]),min(end,b["at"])
            if lo>=hi:
                continue
            span=b["at"]-a["at"]
            if span>max_gap:
                report["status"]="gap"
                break
            # Integrate y=a.value + slope*(t-a.at) directly, not via trapezoids.
            slope=Fraction(b["value"]-a["value"],span)
            area+=a["value"]*(hi-lo)+slope*((hi-a["at"])**2-(lo-a["at"])**2)/2
        else:
            report.update(status="covered",integral=wire(area))
    return dict(points=out,area=report)


def good_cases():
    return [
        MAIN, dict(MAIN,start=4,end=6),dict(MAIN,start=-2,end=7),dict(MAIN,start=1,end=4),
        dict(MAIN,max_gap=8,start=4,end=12,times=[]),
        dict(MAIN,samples=[row(-1,MIN),row(1,MAX)],times=[0,-1,1],start=-1,end=1,max_gap=2),
        dict(MAIN,samples=[row(MIN,1),row(-1,1),row(0,1),row(MAX,1)],
             times=[MIN+1,-1,0,MAX-1],start=MIN,end=MAX,max_gap=MAX),
        dict(MAIN,samples=[row(MIN,7),row(MAX,0)],times=[MIN,0,MAX],start=-1,end=1,max_gap=MAX),
        dict(MAIN,samples=[row(0,1),row(3,7),row(8,-1),row(13,5)],
             times=[1,4,11],start=1,end=11,max_gap=5),
    ]


def verify(binary,scratch):
    flow=HERE/"flow.loom"
    portable,inp=scratch/"portable.json",scratch/"input.json"

    def cli(*args,denied=False):
        p=subprocess.run([binary,*args],cwd=scratch,stdin=subprocess.DEVNULL,capture_output=True,timeout=20)
        if denied:
            assert p.returncode==1 and not p.stdout,"refusal produced output"
        else:
            assert p.returncode==0 and not p.stderr,"unexpected native refusal"
        return p.stdout

    portable.write_bytes(cli("compile-text",flow))

    def run(data,denied=False):
        inp.write_text(json.dumps(data),encoding="utf8")
        a=cli("run-text",flow,"--input",inp,denied=denied)
        b=cli("run",portable,"--input",inp,denied=denied)
        assert a==b
        if not denied:
            assert json.loads(a)==oracle(**data)

    text=(HERE/"input.json").read_bytes().decode()
    assert json.loads(text)==MAIN
    assert json.loads((HERE/"expected.json").read_bytes())==oracle(**MAIN)
    assert json.loads((HERE/"workspace.json").read_bytes())==dict(format="atomloom.studio.workspace",
        version=1,formula=flow.read_bytes().decode(),inputs=text)
    for data in good_cases():
        run(data)
    for invalid in (
        dict(max_gap=0),dict(start=2,end=2),dict(start=3,end=2),dict(times=[0,False]),
        dict(samples=[row(0,1)]),dict(samples=[row(1,1),row(0,2)]),
        dict(samples=[*MAIN["samples"],row(12,10)]),
        dict(samples=[*MAIN["samples"],dict(row(13,1),extra=0)]),
        dict(samples=[row(i,i) for i in range(1025)]),dict(times=list(range(1025))),
    ):
        run(dict(MAIN,**invalid),denied=True)


if __name__=="__main__":
    if sys.argv[1:]==["--oracle-only"]:
        out=oracle(**MAIN)
        assert out==json.loads((HERE/"expected.json").read_bytes())
        assert out["area"]["integral"]==wire(Fraction(-3,2))
        assert [p["status"] for p in out["points"]]==["observed","interpolated","gap","observed","observed","outside","interpolated"]
        whole=oracle(**good_cases()[6])
        assert whole["area"]["integral"]==wire(Fraction(2**64-1))
        assert MAX**2==85070591730234615847396907784232501249
        print("Independent Python antiderivative, exact negative fraction and full signed span verified.")
    else:
        if len(sys.argv)!=2 or not Path(sys.argv[1]).is_absolute():
            raise SystemExit("usage: check.py /absolute/path/to/atomloom")
        with TemporaryDirectory(prefix="atomloom-linear-rational-") as directory:
            verify(Path(sys.argv[1]),Path(directory))
        print("Linear rational series: 9 exact text/portable cases and 10 dual no-output refusals.")
