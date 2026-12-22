"""Exact offline Cartesian-product oracle for timestamp lag comparisons."""
import json
from pathlib import Path
import random
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE=Path(__file__).resolve().parent
MAX=2**63-1
MIN=-MAX-1


def row(at,value):
    return dict(at=at,value=value)


MAIN=dict(left=[row(0,12),row(5,8),row(9,13),row(13,9)],
          right=[row(2,12),row(5,7),row(7,8),row(11,12),row(16,17)],
          lags=[2,0,-2,99])
EXTREME=dict(left=[row(MIN,MAX),row(0,MIN),row(MAX,MAX)],
             right=[row(MIN,MIN),row(-1,0),row(0,MAX),row(MAX,MIN)],
             lags=[MIN,0,MAX,1])


def oracle(left,right,lags):
    result=[]
    for lag in lags:
        # Independent arbitrary-precision Cartesian join, not a two-pointer sweep.
        values=[abs(a["value"]-b["value"]) for a in left for b in right
                if a["at"]+lag==b["at"]]
        result.append(dict(lag=lag,paired=len(values),
                           left_unpaired=len(left)-len(values),right_unpaired=len(right)-len(values),
                           absolute_error_sum=str(sum(values)) if values else None))
    return result


def synth_cases():
    rng=random.Random(27011)
    for i in range(8):
        yield dict(left=[row(t,rng.randrange(-100,100)) for t in sorted(rng.sample(range(-20,21),i+1))],
                   right=[row(t,rng.randrange(-100,100)) for t in sorted(rng.sample(range(-20,21),9-i))],
                   lags=rng.sample(range(-6,7),6))


def verify(binary,scratch):
    flow=HERE/"flow.loom"
    portable,inputs=scratch/"portable.json",scratch/"inputs.json"

    def cli(*args,denied=False):
        p=subprocess.run([binary,*args],cwd=scratch,stdin=subprocess.DEVNULL,capture_output=True,timeout=20)
        if denied:
            assert p.returncode==1 and not p.stdout,"expected no partial output"
        else:
            assert p.returncode==0 and not p.stderr,"unexpected native failure"
        return p.stdout

    portable.write_bytes(cli("compile-text",flow))

    def execute(data,denied=False):
        inputs.write_text(json.dumps(data),encoding="utf8")
        a=cli("run-text",flow,"--input",inputs,denied=denied)
        b=cli("run",portable,"--input",inputs,denied=denied)
        assert a==b
        if not denied:
            assert json.loads(a)==dict(comparison=oracle(**data))

    saved=(HERE/"input.json").read_bytes().decode()
    assert json.loads(saved)==MAIN
    assert json.loads((HERE/"expected.json").read_bytes())==dict(comparison=oracle(**MAIN))
    assert json.loads((HERE/"workspace.json").read_bytes())==dict(
        format="atomloom.studio.workspace",version=1,formula=flow.read_bytes().decode(),inputs=saved)
    equal_zero=dict(left=[row(0,7)],right=[row(0,7)],lags=[1,0])
    for data in (MAIN,EXTREME,equal_zero,dict(left=[],right=MAIN["right"],lags=[0]),*synth_cases()):
        execute(data)
    for bad in (dict(MAIN,lags=[]),dict(MAIN,lags=[0,0]),dict(MAIN,lags=[0,True]),
                dict(MAIN,lags=list(range(34))),dict(MAIN,right=[row(1,2),row(1,3)]),
                dict(MAIN,left=list(reversed(MAIN["left"]))),
                dict(MAIN,right=[*MAIN["right"],row(17,True)]),
                dict(MAIN,right=[*MAIN["right"],dict(row(17,2),extra=0)]),
                dict(MAIN,left=[row(i,i) for i in range(1025)])):
        execute(bad,denied=True)


if __name__=="__main__":
    if sys.argv[1:]==["--oracle-only"]:
        assert [r["absolute_error_sum"] for r in oracle(**MAIN)]==["1","1","8",None]
        assert [r["absolute_error_sum"] for r in oracle(**EXTREME)]==[
            "9223372036854775807","55340232221128654845","9223372036854775807",None]
        assert json.loads((HERE/"expected.json").read_bytes())==dict(comparison=oracle(**MAIN))
        assert len(list(synth_cases()))==8
        print("Independent Cartesian oracle: synthetic and exact full signed boundary fixtures verified.")
    else:
        if len(sys.argv)!=2 or not Path(sys.argv[1]).is_absolute():
            raise SystemExit("usage: check.py /absolute/path/to/atomloom")
        with TemporaryDirectory(prefix="atomloom-lag-") as directory:
            verify(Path(sys.argv[1]),Path(directory))
        print("Aligned lag: 12 exact text/portable fixtures and 9 dual no-output refusals.")
