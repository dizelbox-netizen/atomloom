"""Independent full-SHA integer oracle for saved groups, both stock DSL forms."""
import argparse
import collections
import hashlib
import json
import random
import struct
import subprocess
import tempfile
from pathlib import Path

p=argparse.ArgumentParser(description=__doc__)
p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
a=p.parse_args();cli=a.cli.resolve(strict=True)
assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
here=Path(__file__).resolve().parent
def oracle(data):
    counts=collections.Counter(r["subject"] for r in data["rows"])
    ns=data["namespace"].encode()
    def bucket(g):
        raw=g.encode()
        payload=b"atomloom/records/group-buckets/v1\0"+struct.pack(">I",len(ns))+ns+struct.pack(">I",len(raw))+raw
        return int.from_bytes(hashlib.sha256(payload).digest(),"big")%data["bucket_count"]
    mapping=[dict(group=g,bucket=bucket(g),count=counts[g]) for g in sorted(counts,key=lambda x:x.encode())]
    by={r["group"]:r for r in mapping}
    return dict(assignments=mapping,assigned=[dict(left=r,right=by[r["subject"]]) for r in data["rows"]])
with tempfile.TemporaryDirectory() as tmp:
    path=Path(tmp)/"input.json"
    def test(d,reject=False):
        path.write_text(json.dumps(d,ensure_ascii=False))
        calls=[subprocess.run([cli,cmd,here/f,"--input",path],capture_output=True,timeout=20) for cmd,f in [("run-text","flow.loom"),("run","flow.loom.json")]]
        if reject:
            assert all(r.returncode and not r.stdout for r in calls),calls
        else:
            assert all(not r.returncode and not r.stderr for r in calls),calls
            assert calls[0].stdout==calls[1].stdout and json.loads(calls[0].stdout)==oracle(d)
    inp=json.loads((here/"input.json").read_bytes())
    assert oracle(inp)==json.loads((here/"expected.json").read_bytes())
    test(inp)
    rng=random.Random(81429)
    for n in (2,7,128):
        for ns in ("a","a\0b","β","\x00"):
            rows=[dict(subject=rng.choice(["x","X","β","😀","a\0","a","é","e\u0301"]),v=i) for i in range(60)]
            d=dict(rows=rows,namespace=ns,bucket_count=n)
            test(d);rng.shuffle(rows);test(d)
    test(dict(rows=[],namespace="empty",bucket_count=2))
    for v in (None,True,7,"","\ufffd","x"*129):
        test(dict(rows=[dict(subject=v)],namespace="bad",bucket_count=7),True)
print("PASS independent SHA-256 group mapping and join parity, 26 exact inputs and six whole-result refusals")
