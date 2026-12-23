"""Independent brute-force typed tuple and interval-containment oracle."""
import argparse
import hashlib
import json
from pathlib import Path
import random
import subprocess
import tempfile
HERE=Path(__file__).resolve().parent
MIN,MAX=-(1<<63),(1<<63)-1
def key(v):
    return tuple((type(x).__name__,x) for x in v)
def oracle(d):
    out=[]
    for i,event in enumerate(d["events"]):
        group=[(j,w) for j,w in enumerate(d["intervals"]) if key(w["key"])==key(event["key"])]
        found=[(j,w) for j,w in group if w["start"]<=event["at"]<w["end"]]
        assert len(found)<=1
        j,w=found[0] if found else (None,None)
        out.append(dict(event_ordinal=i,state="matched" if found else "gap" if group else "unknown_key",
                        interval_ordinal=j,start=w["start"] if found else None,end=w["end"] if found else None))
    return dict(matches=out)
def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    args=p.parse_args();cli=args.cli.resolve(strict=True)
    assert hashlib.sha256(cli.read_bytes()).hexdigest()==args.expected_cli_sha256
    def call(*argv):return subprocess.run([str(cli),*map(str,argv)],capture_output=True,timeout=20)
    compiled=call("compile-text",HERE/"flow.loom")
    assert compiled.returncode==0 and not compiled.stderr
    assert json.loads(compiled.stdout)==json.loads((HERE/"flow.loom.json").read_bytes())
    fixture=json.loads((HERE/"input.json").read_bytes())
    assert oracle(fixture)==json.loads((HERE/"expected.json").read_bytes())
    good=bad=0
    with tempfile.TemporaryDirectory(prefix="keyed-validity-proof-") as tmp:
        path=Path(tmp)/"input.json"
        def check(d,reject=False):
            nonlocal good,bad
            path.write_text(json.dumps(d,separators=(",",":"),ensure_ascii=True),encoding="utf-8")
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
        check(dict(fixture,events=[]))
        check(dict(fixture,intervals=[]))
        check(dict(key_kinds=["string","string"],events=[dict(key=["a,b","c"],at=1),dict(key=["a","b,c"],at=1)],
                   intervals=[dict(key=["a,b","c"],start=0,end=2)]))
        rng=random.Random(77612)
        keys=[["a\u0301",1,False],["á",1,False],["🚀",1,True],["a",MIN,True],["a",MAX,False]]
        for _ in range(35):
            intervals=[]
            for k in keys:
                endpoints=sorted(rng.sample(range(-30,31),6))
                for i in range(0,6,2):
                    if rng.randrange(4):intervals.append(dict(key=k,start=endpoints[i],end=endpoints[i+1]))
            events=[dict(key=rng.choice(keys),at=rng.randrange(-35,36)) for _ in range(20)]
            events.append(events[0])
            d=dict(events=events,intervals=intervals,key_kinds=["string","int64","bool"])
            check(d)
            rng.shuffle(intervals);check(d)
        k=["a"];w=dict(key=k,start=0,end=5);event=dict(key=k,at=1)
        def data(ev,ws,ks=["string"]):return dict(events=ev,intervals=ws,key_kinds=ks)
        for badwin in (dict(w,start=4,end=6),w,dict(w,end=0),dict(w,start=6),dict(w,key=[True]),
                       dict(w,key=[""]),dict(w,key=["\ufffd"]),dict(w,extra=1)):
            check(data([event],[w,badwin]),True)
        check(data([],[w,dict(w,start=1,end=2)]),True)
        for e in (dict(event,key=[]),dict(event,key=[1]),dict(event,at=True),dict(event,at="1"),dict(event,extra=True)):
            check(data([event,e],[w]),True)
        check(data([event],[w],[]),True)
        check(data([],[],["string"]*9),True)
        check(data([event],[w],["int64"]),True)
        check(data([dict(key=["a"*257],at=1)],[]),True)
        check(data([dict(key=["\x00"*256]*8,at=1)],[],["string"]*8),True)
        check(data([dict(key=["a"*256]*8,at=1)],[],["string"]*8))
    print(f"PASS {good} exact and {bad} refusals, both native DSL forms")
if __name__=="__main__":
    main()
