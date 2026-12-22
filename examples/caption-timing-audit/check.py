"""Independent millisecond endpoint reference; actual stock text/portable CLI."""
import json
import pathlib
import subprocess
import sys
import tempfile

here=pathlib.Path(__file__).resolve().parent
cli=pathlib.Path(sys.argv[1]).resolve(strict=True)
flow=here/"flow.loom"
stock=[(0,1000),(200,400),(850,1200),(1200,1500),(1600,1700),(2000,2100),(850,900),(1800,1900)]
def stamp(ms):
    return f"{ms//3600000:02d}:{ms//60000%60:02d}:{ms//1000%60:02d},{ms%1000:03d}"

def srt(ranges):
    return "\n\n".join(f"{i}\n{stamp(a)} --> {stamp(b)}\nSynthetic line {i}" for i,(a,b) in enumerate(ranges,1))+"\n" if ranges else ""

def oracle(ranges, cutoff):
    order=sorted(range(len(ranges)),key=lambda i:ranges[i][0])
    pairs=[]
    for x in order:
        for y in order:
            if x>=y: continue
            a,b=ranges[x]; c,d=ranges[y]
            start,end=max(a,c),min(b,d)
            if start<end:
                pairs.append(dict(left_id=str(x+1),right_id=str(y+1),start_ms=start,end_ms=end,duration_ms=end-start))
    endpoints=sorted({x for row in ranges for x in row})
    gaps=[]
    # A complete empty interval between consecutive cue endpoints is one
    # internal gap. A union endpoint never splits an uncovered component.
    for a,b in zip(endpoints,endpoints[1:]):
        if b-a<cutoff and not any(x<=a<y for x,y in ranges):
            gaps.append(dict(start_ms=a,end_ms=b,duration_ms=b-a))
    return dict(cue_count=len(ranges),overlap_count=len(pairs),short_gap_count=len(gaps),overlaps_ms=pairs,short_gaps_ms=gaps)

with tempfile.TemporaryDirectory() as tmp:
    tmp=pathlib.Path(tmp); data=tmp/"input.json"; portable=tmp/"portable.json"
    portable.write_bytes(subprocess.check_output([cli,"compile-text",flow],timeout=10))
    def run(text,cutoff,built=False):
        data.write_text(json.dumps({"srt":text,"short_gap_ms":cutoff}))
        return subprocess.run([cli,"run" if built else "run-text",portable if built else flow,"--input",data],capture_output=True,timeout=10)
    assert json.loads((here/"input.json").read_text())==dict(srt=srt(stock),short_gap_ms=200)
    for rows,cut in [(stock,200),(stock,100),(stock,1),([],200),
                     ([(100,200),(150,175),(200,300),(500,550)],300),
                     ([(150,350),(100,200),(100,500),(350,500),(500,510)],200),
                     ([(0,100)]*16,150), ([(359999997,359999999)],200)]:
        for built in (False,True):
            r=run(srt(rows),cut,built)
            assert r.returncode==0,r.stderr
            assert json.loads(r.stdout)==oracle(rows,cut),r.stdout
    for text,cut in [(srt(stock),0), (srt(stock),360000001), (srt([(0,100)]*17),200),
                     (srt(stock).replace("Synthetic line 1","bad\x00"),200),
                     (srt(stock).replace("Synthetic line 1"," "),200),
                     (srt(stock).replace("00:00:00,000 -->","00:00:02,000 -->"),200),
                     (srt(stock).replace("1\n00:", "01\n00:",1),200)]:
        r=run(text,cut)
        assert r.returncode and not r.stdout,r
print("Exact all pair overlaps and interior short gaps; half-open, ties, 16 dense cues, no text, portable parity")
