"""Offline exact native parity and independent grouped trace oracle."""
from collections import defaultdict
from itertools import groupby
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

if not __debug__ or len(sys.argv)!=2:
    raise SystemExit("usage (no optimization): python3 -B check.py /trusted/atomloom")
HERE=Path(__file__).resolve().parent
CLI=Path(sys.argv[1]).resolve(strict=True)
source=HERE/"flow.loom"
portable=HERE/"flow.loom.json"
sample=(HERE/"input.json").read_bytes()
workspace=json.loads((HERE/"workspace.json").read_bytes())
assert workspace==dict(format="atomloom.studio.workspace",version=1,
    formula=source.read_bytes().decode("utf-8"),inputs=sample.decode("utf-8"))
base=json.loads(sample)


def measures(events):
    route=[dict(team=team,event_count=len(list(rows))) for team,rows in groupby(events,key=lambda r:r["team"])]
    path=[r["team"] for r in route]
    windows=[dict(start_run=i,**{"from":a},via=b,back=c)
             for i,(a,b,c) in enumerate(zip(path,path[1:],path[2:])) if a==c]
    return dict(observed_events=len(events),route=route,transfers=max(0,len(route)-1),
                eligible_return_windows=max(0,len(route)-2),immediate_returns=len(windows),return_windows=windows)


def reference(x):
    groups=defaultdict(list)
    for r in x["events"]:
        groups[r["case"]].append(r)
    reports=[]
    for case, events in groups.items():
        assert len({e["source_ordinal"] for e in events})==len(events)
        tied=len({e["tick"] for e in events})!=len(events)
        report=dict(case_key=[case])
        if tied and not x["trust_source_ties"]:
            reports.append(dict(report,status="ambiguous_equal_tick",observed_events=len(events),
                                through_last_event=None,through_first_resolution=None))
            continue
        ordered=sorted(events,key=lambda r:(r["tick"],r["source_ordinal"]))
        through_first=dict(status="not_observed")
        for i,r in enumerate(ordered):
            if r["phase"]=="resolved":
                through_first=dict(measures(ordered[:i+1]),status="observed",resolution_rank=i+1,
                                   later_observed_events=len(ordered)-i-1,
                                   later_queued_events=sum(e["phase"]=="queued" for e in ordered[i+1:]))
                break
        reports.append(dict(report,status="measured",order_basis="tick_then_trusted_source_ordinal" if tied else "tick",
                            through_last_event=measures(ordered),through_first_resolution=through_first))
    measured=sum(r["status"]=="measured" for r in reports)
    return dict(cases=reports,cases_seen=len(reports),cases_measured=measured,
                cases_order_ambiguous=len(reports)-measured)


with TemporaryDirectory() as scratch:
    data=Path(scratch)/"sample.json"
    def invoke(*args,denied=False):
        p=subprocess.run([CLI,*args],cwd=scratch,stdin=subprocess.DEVNULL,capture_output=True,timeout=20)
        if denied:
            assert p.returncode==1 and not p.stdout,(p.returncode,p.stderr)
        else:
            assert p.returncode==0 and not p.stderr,(p.returncode,p.stderr)
        return p.stdout
    assert invoke("compile-text",source)==portable.read_bytes()
    def both(inputs,denied=False):
        data.write_text(json.dumps(inputs),encoding="utf-8")
        a=invoke("run-text",source,"--input",data,denied=denied)
        b=invoke("run",portable,"--input",data,denied=denied)
        assert a==b
        if not denied:
            assert json.loads(a)==reference(inputs)
            return json.loads(a)
    assert both(base)==json.loads((HERE/"expected.json").read_bytes())
    assert both(dict(base,events=base["events"][::-1]))==reference(base)
    original=base["events"]
    tie=[dict(r,tick=4) if i==2 else r for i,r in enumerate(original)]
    peer=[dict(original[0],case="sole-unresolved")]
    both(dict(base,events=tie+peer))
    both(dict(base,events=tie[::-1]+peer,trust_source_ties=True))
    both(dict(base,events=[]))
    both(dict(base,events=[dict(original[0],tick=-(2**63)),dict(original[-1],tick=2**63-1)]))
    bad=[original+[dict(original[0],tick=99)],
         original+[dict(original[0],tick=99,source_ordinal=True)],
         original+[dict(original[0],tick=99,phase="done")],
         [dict(original[0],source_ordinal=i) for i in range(129)],
         [dict(original[0],private_column="fictional_extra")],
         [dict(original[0],team="")]]
    for events in bad:both(dict(base,events=events),denied=True)
    print("PASS incident handoff lab: 6 exact positive cases and 6 atomic refusals in both DSL forms")
