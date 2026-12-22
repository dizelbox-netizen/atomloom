"""Verify synthetic confirmation events against an independent streak oracle."""
import json
from pathlib import Path
import random
import subprocess
import sys
import tempfile


def require(ok, message):
    if not ok:
        raise SystemExit(message)


def fixture(pairs, enter=10, exit=4, high=2, low=2, gap=3):
    return {"samples":[{"at":a,"value":v} for a,v in pairs],
            "enter_threshold":enter,"exit_threshold":exit,"enter_count":high,
            "exit_count":low,"max_interval":gap}


def oracle(data):
    active = False
    observed = []
    history = []
    previous = None
    for r in data["samples"]:
        at, value = r["at"], r["value"]
        if previous is not None and at - previous > data["max_interval"]:
            history.clear()
        previous = at
        if (active and value <= data["exit_threshold"]) or (not active and value >= data["enter_threshold"]):
            history.append(at)
        else:
            history.clear()
        need = data["exit_count"] if active else data["enter_count"]
        if len(history) == need:
            active = not active
            observed.append({"at":at,"since":history[0],"active":active})
            history.clear()
    return {"events":observed}


def main():
    require(len(sys.argv)==2, "usage: check.py /path/to/atomloom")
    binary=Path(sys.argv[1]).resolve(strict=True)
    root=Path(__file__).resolve().parent
    rng=random.Random(603)
    normal=fixture([(0,12),(1,7),(3,10),(6,12),(7,6),(8,3),(14,3),
                    (15,12),(16,4),(19,3),(20,12),(24,11),(25,10)])
    require(oracle(normal)=={"events":[{"at":6,"since":3,"active":True},
            {"at":19,"since":16,"active":False},{"at":25,"since":24,"active":True}]},
            "Independent literal fixture mismatch")
    cases=[normal,fixture([(-(1<<63),12),(0,12),((1<<63)-1,12)],gap=(1<<63)-1),
           fixture([(-(1<<63),12),((1<<63)-1,4)],high=1,low=1,gap=(1<<63)-1)]
    for _ in range(12):
        at=-100
        timeline=[]
        for _ in range(rng.randrange(0,25)):
            at+=rng.randint(1,6)
            timeline.append((at,rng.randint(0,15)))
        cases.append(fixture(timeline,high=rng.randint(1,4),low=rng.randint(1,4),gap=rng.randint(1,7)))
    with tempfile.TemporaryDirectory(prefix="atomloom-hysteresis-") as scratch:
        input_path=Path(scratch,"input.json")
        def native(*args):
            return subprocess.run([binary,*args],cwd=scratch,stdin=subprocess.DEVNULL,
                                  capture_output=True,timeout=15,check=False)
        compiled=native("compile-text",root/"flow.loom")
        require(compiled.returncode==0 and json.loads(compiled.stdout)==
                json.loads((root/"flow.loom.json").read_bytes()),"Portable plan mismatch")
        for data in cases:
            input_path.write_text(json.dumps(data),encoding="utf-8")
            for cmd,name in (("run-text","flow.loom"),("run","flow.loom.json")):
                r=native(cmd,root/name,"--input",input_path)
                require(r.returncode==0 and not r.stderr and json.loads(r.stdout)==oracle(data),
                        "Native confirmation differs from independent synthetic oracle")
        bad=fixture([(1,11),(1,4)],high=1,low=1)
        input_path.write_text(json.dumps(bad),encoding="utf-8")
        r=native("run-text",root/"flow.loom","--input",input_path)
        require(r.returncode and not r.stdout,"An early transition concealed malformed rows")
    print("Equipment hysteresis: exact observed confirmations, noise/gap reset, and invalid-tail refusal verified.")


if __name__=="__main__":
    main()
