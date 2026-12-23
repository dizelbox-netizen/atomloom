"""Independent integer oracle and actual stock CLI replay of the lab.

All observations are synthetic. The oracle does not invoke native atoms to
generate expected scores, choose the frontier or determine abstention.
"""
import argparse
import hashlib
import json
from pathlib import Path
import subprocess
import tempfile

HERE=Path(__file__).resolve().parent

def digest(b):return hashlib.sha256(b).hexdigest()

def candidates(data,axis):
    return [dict(id=str(i),index=i,value=data[axis+"_start"]+i*data[axis+"_step"]) for i in range(data[axis+"_count"])]

def score(slope,offset,rows,tolerance):
    predictions=[dict(id=row["id"],pressure_tick=row["pressure_tick"],measured=row["flow_ml_min"],predicted=slope*row["pressure_tick"]+offset) for row in rows]
    errors=[row["measured"]-row["predicted"] for row in predictions]
    return dict(slope=slope,offset=offset,count=len(errors),within=sum(abs(e)<=tolerance for e in errors),sum_abs_error=sum(map(abs,errors)),max_abs_error=max(map(abs,errors),default=0),sum_error=sum(errors),predictions=predictions)

def oracle(data):
    slopes,offsets=candidates(data,"slope"),candidates(data,"offset")
    scores=[score(s["value"],o["value"],data["calibration"],data["tolerance"]) for s in slopes for o in offsets]
    feasible=[c for c in scores if c["count"]>=data["calibration_min_count"] and c["max_abs_error"]<=data["calibration_max_error"]]
    def dominates(a,b):
        keys=("sum_abs_error","max_abs_error")
        return all(a[k]<=b[k] for k in keys) and any(a[k]<b[k] for k in keys)
    frontier=[c for c in feasible if not any(dominates(a,c) for a in feasible)]
    if len(frontier)!=1:
        holdout=dict(decision="abstain_calibration",evaluated=False,count_pass=False,max_error_pass=False,strict_improvement=False,candidate={},incumbent={})
    else:
        c0=frontier[0]
        candidate=score(c0["slope"],c0["offset"],data["holdout"],data["tolerance"])
        incumbent=score(data["incumbent_slope"],data["incumbent_offset"],data["holdout"],data["tolerance"])
        count_pass=candidate["count"]>=data["holdout_min_count"]
        max_error_pass=candidate["max_abs_error"]<=data["holdout_max_error"]
        strict_improvement=candidate["sum_abs_error"]<incumbent["sum_abs_error"]
        decision="recommend_for_review" if count_pass and max_error_pass and strict_improvement else "abstain_holdout"
        holdout=dict(decision=decision,evaluated=True,count_pass=count_pass,max_error_pass=max_error_pass,strict_improvement=strict_improvement,candidate=candidate,incumbent=incumbent)
    return dict(slope_grid=slopes,offset_grid=offsets,calibration_candidates=scores,feasible=feasible,frontier=frontier,frontier_count=len(frontier),holdout=holdout)

def load():
    return json.loads((HERE/"input.json").read_text())

def replace_flow(rows,values):
    return [dict(r,flow_ml_min=v) for r,v in zip(rows,values)]

def check(cli,write_expected=False):
    data=load();expected=oracle(data)
    assert expected["frontier_count"]==1 and expected["frontier"][0]["slope"]==3 and expected["frontier"][0]["offset"]==2
    assert expected["holdout"]["decision"]=="recommend_for_review"
    if write_expected:(HERE/"expected.json").write_text(json.dumps(expected,indent=2)+"\n")
    assert json.loads((HERE/"expected.json").read_text())==expected

    def run(*args,reject=False):
        p=subprocess.run([cli,*args],capture_output=True,timeout=30)
        if reject:
            assert p.returncode!=0 and not p.stdout.strip(),(args,p.returncode,p.stdout,p.stderr)
        else:
            assert p.returncode==0 and not p.stderr,(args,p.returncode,p.stdout[:100],p.stderr)
        return p.stdout

    src=HERE/"flow.loom";portable=HERE/"flow.loom.json";workspace=HERE/"Flow-Calibration-Lab-Workspace.json"
    assert json.loads(run("compile-text",src))==json.loads(portable.read_text())
    w=json.loads(workspace.read_text())
    assert w==dict(format="atomloom.studio.workspace",version=1,formula=src.read_text(),inputs=(HERE/"input.json").read_text())
    whash=digest(workspace.read_bytes());contract=json.loads(run("check-workspace",workspace,"--expect-workspace",whash))
    plan=contract["plan_hash"];assert len(plan)==64
    # Explicit integrity checks are exercised; never treat an unreviewed edit
    # as an authorization to run live actions. This is stock pure synthetic.
    run("run-workspace",workspace,"--expect-plan","0"*64,"--expect-workspace",whash,reject=True)
    run("run-workspace",workspace,"--expect-plan",plan,"--expect-workspace","0"*64,reject=True)

    with tempfile.TemporaryDirectory(prefix="flow-calibration-lab-") as tmp:
        f=Path(tmp)/"input.json"
        pass_cases=[]
        def replay(name,obj,decision,frontier=None,reject=False):
            f.write_text(json.dumps(obj),encoding="utf-8")
            a=run("run-text",src,"--input",f,reject=reject)
            b=run("run",portable,"--input",f,reject=reject)
            if reject:
                pass_cases.append(dict(name=name,expected="whole_refusal"))
                return
            want=oracle(obj)
            assert a==b,(name,"transport bytes differ")
            got=json.loads(a)
            assert got==want,(name,got,want)
            assert got["holdout"]["decision"]==decision,(name,got["holdout"])
            if frontier is not None:assert got["frontier_count"]==frontier,(name,got["frontier_count"])
            pass_cases.append(dict(name=name,candidate_count=len(got["calibration_candidates"]),feasible_count=len(got["feasible"]),frontier_count=got["frontier_count"],heldout_evaluated=got["holdout"]["evaluated"],decision=decision))
            return a

        main=replay("calibration_then_holdout",data,"recommend_for_review",1)
        work=run("run-workspace",workspace,"--expect-plan",plan,"--expect-workspace",whash)
        assert work==main
        shift=dict(data,holdout=replace_flow(data["holdout"],[12,14]))
        shift_wire=replay("heldout_shift",shift,"abstain_holdout",1)
        assert json.loads((HERE/"holdout-shift.input.json").read_text())==shift
        alt=HERE/"Flow-Calibration-Shift-Workspace.json";alt_sha=digest(alt.read_bytes())
        assert json.loads(alt.read_text())==dict(format="atomloom.studio.workspace",version=1,formula=src.read_text(),inputs=(HERE/"holdout-shift.input.json").read_text())
        assert json.loads(run("check-workspace",alt,"--expect-workspace",alt_sha))["plan_hash"]==plan
        assert run("run-workspace",alt,"--expect-plan",plan,"--expect-workspace",alt_sha)==shift_wire
        replay("heldout_equal",dict(data,holdout=[dict(id=f"test-{i}",pressure_tick=0,flow_ml_min=2) for i in range(2)]),"abstain_holdout",1)
        replay("holdout_count_floor",dict(data,holdout_min_count=3),"abstain_holdout",1)
        # True multi-objective tradeoff: frontier contains two distinct score vectors.
        trade=dict(data,calibration=replace_flow(data["calibration"],[3,3,4,14]),calibration_max_error=5)
        assert len({(c["sum_abs_error"],c["max_abs_error"]) for c in oracle(trade)["frontier"]})>1
        trade_wire=replay("pareto_tradeoff",trade,"abstain_calibration",3)
        assert json.loads((HERE/"calibration-tradeoff.input.json").read_text())==trade
        alt=HERE/"Flow-Calibration-Tradeoff-Workspace.json";alt_sha=digest(alt.read_bytes())
        assert json.loads(alt.read_text())==dict(format="atomloom.studio.workspace",version=1,formula=src.read_text(),inputs=(HERE/"calibration-tradeoff.input.json").read_text())
        assert json.loads(run("check-workspace",alt,"--expect-workspace",alt_sha))["plan_hash"]==plan
        assert run("run-workspace",alt,"--expect-plan",plan,"--expect-workspace",alt_sha)==trade_wire
        # A deliberately malformed held-out measurement proves the skipped
        # branch is not evaluated on a nonunique calibration frontier.
        tied=dict(data,calibration=[dict(id=f"cal-{i}",pressure_tick=1,flow_ml_min=4) for i in range(4)],holdout=[dict(id="unread-heldout")])
        replay("calibration_tie_skips_holdout",tied,"abstain_calibration",3)
        replay("no_feasible",dict(data,calibration_max_error=0),"abstain_calibration",0)
        replay("calibration_count_floor",dict(data,calibration_min_count=5),"abstain_calibration",0)
        replay("reverse_grid",dict(data,slope_start=4,slope_step=-1,offset_start=2,offset_step=-1),"recommend_for_review",1)
        cap=dict(data,slope_start=1,slope_count=4,offset_count=4,calibration_min_count=8,holdout_min_count=8,calibration_max_error=0,calibration=[dict(id=f"cal-{i}",pressure_tick=i,flow_ml_min=3*i+2) for i in range(1,9)],holdout=[dict(id=f"test-{i}",pressure_tick=i,flow_ml_min=3*i+2) for i in range(9,17)])
        replay("actual_grid_and_sample_caps",cap,"recommend_for_review",1)
        replay("overlap_reject",dict(data,holdout=[dict(data["holdout"][0],id="cal-1")]),None,reject=True)
        replay("duplicate_sample_reject",dict(data,calibration=data["calibration"]+[data["calibration"][0]]),None,reject=True)
        replay("grid_cap_reject",dict(data,slope_count=5),None,reject=True)
        replay("grid_duplicate_axis_reject",dict(data,offset_step=0),None,reject=True)
        replay("negative_bound_reject",dict(data,holdout_max_error=-1),None,reject=True)
        replay("sample_cap_reject",dict(data,holdout=[dict(id=f"h-{i}",pressure_tick=i,flow_ml_min=0) for i in range(9)]),None,reject=True)
        replay("selected_holdout_malformed_reject",dict(data,holdout=[dict(id="bad-holdout")]),None,reject=True)
        replay("checked_arithmetic_overflow_reject",dict(data,slope_start=9223372036854775807,slope_count=1),None,reject=True)

    return dict(cli_sha256=digest(cli.read_bytes()),plan_hash=plan,workspace_sha256=whash,source_sha256=digest(src.read_bytes()),portable_sha256=digest(portable.read_bytes()),expected_sha256=digest((HERE/"expected.json").read_bytes()),transports=["run-text","run","run-workspace_pinned"],alternate_workspaces_verified=2,plan_conflict_refused=True,workspace_conflict_refused=True,synthetic_only=True,scenarios=pass_cases)

if __name__=="__main__":
    parser=argparse.ArgumentParser()
    parser.add_argument("cli",type=Path)
    parser.add_argument("--write-expected",action="store_true",help="rebuild checked expected output using independent oracle")
    args=parser.parse_args()
    result=check(args.cli.resolve(strict=True),args.write_expected)
    print(json.dumps(result,indent=2))
