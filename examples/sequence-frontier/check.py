"""Independent finite-set oracle for small exact sequence domains."""
import argparse
import hashlib
import json
from pathlib import Path
import random
import subprocess
import tempfile
HERE=Path(__file__).resolve().parent
MIN,MAX=-(1<<63),(1<<63)-1
def oracle(d):
    s=d["state"];a,b=s["first"],s["last"]
    assert b-a<=1000
    have=set(range(a,b+1 if s["next"] is None else s["next"]))
    for r in s["pending"]:have.update(range(r["first"],r["last"]+1))
    old=len(have)
    have.update(d["seen"])
    fresh=len(have)-old
    nxt=next((v for v in range(a,b+1) if v not in have),None)
    pending=[]
    if nxt is not None:
        for v in sorted(x for x in have if x>nxt):
            if pending and pending[-1]["last"]+1==v:pending[-1]["last"]=v
            else:pending.append(dict(first=v,last=v))
    return dict(updated=dict(state=dict(first=a,last=b,next=nxt,pending=pending),
                             new_unique=fresh,already_seen=len(d["seen"])-fresh))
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
    with tempfile.TemporaryDirectory(prefix="sequence-frontier-proof-") as tmp:
        path=Path(tmp)/"input.json"
        def check(d,reject=False,want=None):
            nonlocal good,bad
            path.write_text(json.dumps(d,separators=(",",":")),encoding="utf-8")
            a=call("run-text",HERE/"flow.loom","--input",path)
            b=call("run",HERE/"flow.loom.json","--input",path)
            if reject:
                assert a.returncode!=0 and b.returncode!=0 and not a.stdout and not b.stdout
                assert a.stderr==b.stderr
                bad+=1
            else:
                assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr
                assert a.stdout==b.stdout and json.loads(a.stdout)==(oracle(d) if want is None else want)
                good+=1
        check(fixture)
        rng=random.Random(43100)
        for _ in range(25):
            first=rng.choice([MIN,MAX-40,-30,0]);last=first+rng.randrange(0,41)
            state=dict(first=first,last=last,next=first,pending=[])
            for __ in range(4):
                seen=[rng.randint(first,last) for _ in range(rng.randrange(0,25))]
                d=dict(state=state,seen=seen)
                check(d)
                state=oracle(d)["updated"]["state"]
                check(dict(state=state,seen=seen))
        reach=dict(first=MIN,last=MAX,next=MIN,pending=[dict(first=MIN+1,last=MAX)])
        check(dict(state=reach,seen=[MIN]),want=dict(updated=dict(state=dict(first=MIN,last=MAX,next=None,pending=[]),new_unique=1,already_seen=0)))
        state=dict(first=0,last=5,next=0,pending=[])
        for invalid in (dict(state,first=6),dict(state,next=-1),dict(state,next=6),
                        dict(state,next=None,pending=[dict(first=1,last=2)]),
                        dict(state,pending=[dict(first=0,last=1)]),dict(state,pending=[dict(first=3,last=2)]),
                        dict(state,pending=[dict(first=4,last=6)]),dict(state,pending=[dict(first=1,last=2),dict(first=3,last=4)]),
                        dict(state,pending=[dict(first=1,last=3),dict(first=3,last=5)]),
                        dict(state,pending=[dict(first=4,last=4),dict(first=1,last=1)]),dict(state,extra=0)):
            check(dict(state=invalid,seen=[]),True)
        for v in (None,"0",True,-1,6,0.5):
            check(dict(state=state,seen=[0,v]),True)
    print(f"PASS {good} exact and {bad} refusals, both native DSL forms")
if __name__=="__main__":
    main()
