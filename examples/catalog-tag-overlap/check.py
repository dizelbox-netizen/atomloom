"""Independently rank a synthetic catalog using Python Fraction."""
from fractions import Fraction
import json
from pathlib import Path
import random
import subprocess
import sys
import tempfile


def require(ok, msg):
    if not ok:
        raise SystemExit(msg)


def main():
    require(len(sys.argv)==2, "usage: check.py /path/to/atomloom")
    binary=Path(sys.argv[1]).resolve(strict=True)
    root=Path(__file__).resolve().parent
    formula=root/"flow.loom"
    portable=root/"flow.loom.json"
    sample={"query":["capacity","records","records"],"limit":4,"rows":[
        {"id":"partial-first","tags":["capacity","timer"]},
        {"id":"irrelevant","tags":["Capacity","Records"]},
        {"id":"both-plus-one","tags":["capacity","records","time","records"]},
        {"id":"perfect","tags":["records","capacity"]},
        {"id":"partial-second","tags":["timer","records"]},
        {"id":"another","tags":["records"]},
    ]}
    def oracle(data):
        q=set(data["query"])
        scores=[]
        for row in data["rows"]:
            tags=set(row["tags"])
            shared=len(q & tags)
            union=len(q | tags)
            if shared:
                scores.append((Fraction(shared,union),{"id":row["id"],"shared":shared,"union":union}))
        scores.sort(key=lambda pair:pair[0],reverse=True)
        return {"ranked":[value for _,value in scores[:data["limit"]]]}
    require([r["id"] for r in oracle(sample)["ranked"]]==
            ["perfect","both-plus-one","another","partial-first"], "Synthetic oracle drifted")
    rng = random.Random(904)
    cases = [sample,{**sample,"limit":6}]
    for _ in range(12):
        names=["x","X","документ","документ ","sensor","Sensor","seam"]
        cases.append({"query":rng.choices(names,k=rng.randint(1,8)),
                      "limit":rng.randint(1,12),
                      "rows":[{"id":str(j),"tags":rng.choices(names,k=rng.randrange(0,16))} for j in range(15)]})
    with tempfile.TemporaryDirectory(prefix="atomloom-tag-rank-") as folder:
        p=Path(folder,"input.json")
        def run(*argv):
            return subprocess.run([binary,*argv],cwd=folder,stdin=subprocess.DEVNULL,
                                  capture_output=True,timeout=15,check=False)
        compiled=run("compile-text",formula)
        require(compiled.returncode==0 and json.loads(compiled.stdout)==json.loads(portable.read_bytes()),
                "Portable plan mismatch")
        for data in cases:
            p.write_text(json.dumps(data,ensure_ascii=False),encoding="utf-8")
            for mode,path in (("run-text",formula),("run",portable)):
                r=run(mode,path,"--input",p)
                require(r.returncode==0 and not r.stderr and json.loads(r.stdout)==oracle(data),
                        "Native ratio/order differs from independent Fraction oracle")
        malformed={**sample,"limit":1,"rows":[*sample["rows"],{"id":"late","tags":["no",False]}]}
        p.write_text(json.dumps(malformed,ensure_ascii=False),encoding="utf-8")
        r=run("run-text",formula,"--input",p)
        require(r.returncode and not r.stdout, "Malformed unselected tail was not refused")
    print("Catalog tag overlap: exact ratio, stable ties and literal token identity verified.")


if __name__=="__main__":
    main()
