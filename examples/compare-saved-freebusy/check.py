"""Check two saved UTC busy exports with no calendar access."""
from datetime import datetime,timezone
import json
from pathlib import Path
from subprocess import run
import sys
from tempfile import TemporaryDirectory

HERE=Path(__file__).resolve().parent
CLI=Path(sys.argv[1]).resolve(strict=True)
FLOW=HERE/"flow.loom"
PLAN="7e016550af722ba08ef1cf8746acff77dd27d3754b65cfd24bd03a226ae78b33"


def invoke(*args, error=None):
    p=run([CLI,*args],capture_output=True,timeout=10)
    if error:
        assert p.returncode and not p.stdout
        assert json.loads(p.stderr)["code"]==error
        return
    assert p.returncode==0 and not p.stderr, p.stderr
    return p.stdout


def epoch(h,m):
    return int(datetime(2026,2,2,h,m,tzinfo=timezone.utc).timestamp())


def ranges(*rows):
    return [{"start":epoch(*a),"end":epoch(*b)} for a,b in rows]


def without_declarations(text):
    return "\r\n".join(line for line in text.split("\r\n") if not line.startswith("FREEBUSY"))


with TemporaryDirectory(prefix="atomloom-compare-busy-") as temp:
    portable,inputs=Path(temp)/"flow.json",Path(temp)/"input.json"
    portable.write_bytes(invoke("compile-text",FLOW))
    assert {json.loads(invoke(action,file))["plan_hash"] for action,file in
        [("contract-text",FLOW),("contract",portable)]}=={PLAN}

    def both(data, error=None):
        inputs.write_text(json.dumps(data),encoding="utf-8")
        left=invoke("run-text",FLOW,"--input",inputs,error=error)
        right=invoke("run",portable,"--input",inputs,error=error)
        assert left==right
        return None if error else json.loads(left)

    sample=json.loads((HERE/"input.json").read_bytes())
    got=both(sample)
    assert got==json.loads((HERE/"expected.json").read_bytes())=={
        "declared_by_both":ranges(((10,0),(11,0)),((13,30),(14,0))),
        "declared_only_on_left":ranges(((9,0),(10,0)),((13,0),(13,30))),
        "declared_only_on_right":ranges(((11,0),(11,30)),((14,0),(14,30)),((15,0),(15,30))),
        "excluded_tentative_left":1,"excluded_tentative_right":1,
    }
    empty_left=both({**sample,"left_ics":without_declarations(sample["left_ics"])})
    assert empty_left["declared_by_both"]==empty_left["declared_only_on_left"]==[]
    assert empty_left["declared_only_on_right"]==ranges(((10,0),(11,30)),((13,30),(14,30)),((15,0),(15,30)))
    assert both({k:without_declarations(v) for k,v in sample.items()})=={
        "declared_by_both":[],"declared_only_on_left":[],"declared_only_on_right":[],
        "excluded_tentative_left":0,"excluded_tentative_right":0,
    }
    invalid=sample["right_ics"].replace("FBTYPE=BUSY-TENTATIVE","FBTYPE=FREE")
    both({**sample,"right_ics":invalid},error="invalid_input")
print("Two saved freebusy exports: exact UTC overlap and differences, tentative exclusions, empty inputs and atomic refusal.")
