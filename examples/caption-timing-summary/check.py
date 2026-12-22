"""Independent exact timing oracle against stock text and portable CLI."""
from collections import Counter
import json
from pathlib import Path
import subprocess
import sys
import tempfile

here=Path(__file__).resolve().parent
cli=Path(sys.argv[1]).resolve(strict=True)
stock=[(0,1000),(200,400),(850,1200),(1200,1500),(1600,1700),(2000,2100),(850,900),(1800,1900)]
disjoint=[(300*i+10,300*i+200) for i in reversed(range(512))]
dense=[(1000,4000-i%250) for i in range(512)]

def stamp(ms):
    return f"{ms//3600000:02d}:{ms//60000%60:02d}:{ms//1000%60:02d},{ms%1000:03d}"

def sample(rows,limit=2,cutoff=200):
    body="\n\n".join(f"{j}\n{stamp(a)} --> {stamp(b)}\nSynthetic line {j}" for j,(a,b) in enumerate(rows,1))
    return dict(srt=body+"\n" if body else "",short_gap_ms=cutoff,witness_limit=limit)

def oracle(rows,limit,cutoff):
    ordered=sorted(enumerate(rows,1),key=lambda e:(e[1][0],e[0]))
    n=0; w=[]; delta=Counter()
    for j,(right,(a,b)) in enumerate(ordered):
        delta[a]+=1; delta[b]-=1
        for left,(c,d) in ordered[:j]:
            if max(a,c)<min(b,d):
                n+=1
                if len(w)<limit:
                    w.append(dict(left_id=str(left),right_id=str(right),start=max(a,c),end=min(b,d)))
    count=0; gap=None; gaps=[]
    for x,d in sorted(delta.items()):
        nxt=count+d
        if count>0 and nxt==0: gap=x
        if count==0 and nxt>0 and gap is not None and 0<x-gap<cutoff:
            gaps.append(dict(start=gap,end=x,duration=x-gap))
        count=nxt
    return dict(cue_count=len(rows),overlap_count=n,overlap_witnesses_ms=w,truncated=n>len(w),short_gap_count=len(gaps),short_gaps_ms=gaps)

def main():
    flow=here/"flow.loom"
    assert json.loads((here/"input.json").read_text())==sample(stock)
    with tempfile.TemporaryDirectory() as t:
        t=Path(t); data=t/"input.json"; portable=t/"portable.json"
        portable.write_bytes(subprocess.check_output([cli,"compile-text",flow],timeout=10))
        def run(x,mode):
            data.write_text(json.dumps(x))
            return subprocess.run([cli,"run-text" if not mode else "run",flow if not mode else portable,"--input",data],capture_output=True,timeout=10)
        for rows,lim,cut in [(stock,2,200),(stock,0,100),(stock,64,1),(disjoint,7,111),(dense,8,20),([],8,10)]:
            want=oracle(rows,lim,cut)
            outs=[]
            for mode in (0,1,0):
                p=run(sample(rows,lim,cut),mode)
                assert p.returncode==0,p.stderr
                assert json.loads(p.stdout)==want and b"Synthetic line" not in p.stdout
                outs.append(p.stdout)
            assert outs[0]==outs[1]==outs[2]
        assert oracle(disjoint,7,111)["short_gap_count"]==511
        assert oracle(dense,8,20)["overlap_count"]==130816
        for x in [sample(stock,65),sample(stock,-1),sample(stock,1,0),sample([(0,1)]*1025)]:
            p=run(x,0)
            assert p.returncode and not p.stdout
    print("512 disjoint -> 511 exact gaps; 512 dense -> 130816 exact pairs and 8 ordered witnesses; native text/JSON repeat parity")

if __name__=="__main__":
    main()
