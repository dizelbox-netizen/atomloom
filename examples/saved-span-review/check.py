"""Verify an editable saved-trace review against independently authored metrics."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
cases = (HERE / "cases.json").read_bytes()
assert hashlib.sha256(cases).hexdigest() == "c4c145bdcf68bcc037d3e35ad9d18055e6f2e39c691cf7bc0d8b638f658afafb"
CASES = json.loads(cases)

def records(fields, values):
    return [dict(zip(fields, row, strict=True)) for row in values]

def run(binary, root, *args, reject=False):
    proc = subprocess.run([binary,*args], cwd=root, capture_output=True, timeout=10)
    if reject:
        assert proc.returncode != 0 and not proc.stdout, args[0]
        assert json.loads(proc.stderr)["code"] in ("invalid_input", "conflict")
        return None
    assert proc.returncode == 0 and not proc.stderr, proc.stderr
    return proc.stdout

def check(binary, root):
    formula = HERE / "flow.loom"
    portable = root / "flow.json"
    portable.write_bytes(run(binary,root,"compile-text",formula))
    c1 = json.loads(run(binary,root,"contract-text",formula))
    c2 = json.loads(run(binary,root,"contract",portable))
    assert c1 == c2 and c1["output_schema"]["required"] == ["least_uncovered_first","spans"]
    for case in CASES["valid"]:
        rows = records(CASES["fields"], case["spans"])
        metrics = records(CASES["metric_fields"],case["metrics"])
        if any(x["start"]==x["end"] for x in rows):
            # Frozen blind oracle admitted one empty interval; this profile expressly refuses it.
            p = root/"zero.json"
            p.write_text(json.dumps({"earlier":rows,"later":[]}),encoding="utf-8")
            run(binary,root,"run-text",formula,"--input",p,reject=True)
            empty = {(x["trace_id"],x["span_id"]) for x in rows if x["start"]==x["end"]}
            rows = [x for x in rows if (x["trace_id"],x["span_id"]) not in empty]
            metrics = [x for x in metrics if (x["trace_id"],x["span_id"]) not in empty]
        by_id = {(x["trace_id"],x["span_id"]):x for x in rows}
        expected = [by_id[(m["trace_id"],m["span_id"])]|m for m in metrics]
        goal = {"spans":expected,"least_uncovered_first":sorted(expected,key=lambda x:x["uncovered_ticks"])}
        for data in (rows, rows[::-1], rows[1:]+rows[:1]):
            p = root/"case.json"
            p.write_text(json.dumps({"earlier":data[::2],"later":data[1::2]}),encoding="utf-8")
            for mode,path in (("run-text",formula),("run",portable)):
                got = json.loads(run(binary,root,mode,path,"--input",p))
                assert got == goal, (case["name"],mode,got)
    for case in CASES["invalid"]:
        p=root/"bad.json"
        rows=records(CASES["fields"],case["spans"])
        p.write_text(json.dumps({"earlier": rows[:1],"later":rows[1:]}),encoding="utf-8")
        for mode,path in (("run-text",formula),("run",portable)):
            run(binary,root,mode,path,"--input",p,reject=True)
    # A parent exactly MaxInt64 wide with touching children covers its entire interval.
    rows = records(CASES["fields"],[["t","r",None,-9223372036854775808,-1],
                                   ["t","a","r",-9223372036854775808,-2],["t","b","r",-2,-1]])
    p=root/"exact.json"
    p.write_text(json.dumps({"earlier":rows[:2],"later":rows[2:]}),encoding="utf-8")
    output=json.loads(run(binary,root,"run-text",formula,"--input",p))["spans"]
    assert [x for x in output if x["span_id"]=="r"]==[rows[0]|{"wall_ticks":9223372036854775807,"child_union_ticks":9223372036854775807,"uncovered_ticks":0}]
    sample = json.dumps({"earlier":rows[:2],"later":rows[2:]})
    workspace = root/"workspace.json"
    workspace.write_text(json.dumps({"format":"atomloom.studio.workspace","version":1,
                                    "formula":formula.read_text(encoding="utf-8"),"inputs":sample}),encoding="utf-8")
    wpin=hashlib.sha256(workspace.read_bytes()).hexdigest()
    assert json.loads(run(binary,root,"check-workspace",workspace,"--expect-workspace",wpin))==c1
    applied=json.loads(run(binary,root,"run-workspace",workspace,"--expect-plan",c1["plan_hash"],"--expect-workspace",wpin))
    assert applied["spans"]==output
    print("Trace spans: independent integer unions, strict forest refusal, text/portable/Workspace parity.")

if __name__ == "__main__":
    with TemporaryDirectory(prefix="atomloom-span-review-") as temp:
        check(Path(sys.argv[1]).resolve(strict=True),Path(temp))
