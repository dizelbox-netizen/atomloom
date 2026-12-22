"""Counterfactual M1 only. Preserve observations when modelling a dispatch restriction."""
from decimal import Decimal as D
from hashlib import sha256
import json
from pathlib import Path
import shutil
import signal
import subprocess
import sys
import tempfile

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/'protection_opportunity'))
import refresh
from tools.clean_build import build_environment
check,ensure=refresh.check,refresh.ensure
DOC=refresh.DATA.parent/'protection-opportunity-2026-12-20'


def template():
    text=(check.HERE/'week_test.go.in').read_text()
    fields='type weekTrace struct {'
    gate='if trace.Signal == "" {'
    ensure(text.count(fields)==text.count(gate)==1,'unexpected test')
    text=text.replace(fields,fields+'\n Observations []observation')
    text=text.replace(gate,'''
            event := ""
            if state == profitlock.Triggered && bid < peak {
                event = "profitLock"
            } else if d.Exit() {
                event = d.State
            }
            trace.Observations = append(trace.Observations, observation{
                b.End, string(state), d.State, event, bid, limit, net, peak,
            })
            '''+gate)
    return text+'''
type observation struct {
    At time.Time
    Lock, Rescue, Signal string
    Bid, Limit, Net, Peak float64
}
'''


def build(root):
    check.audit.checked(check.audit.RELEASE/'dashboard-r807-source.tar.gz',check.audit.SOURCE_ARCHIVE)
    tree=check.audit.stage(root/'week')
    name='control_impact_test.go'
    (tree/name).write_text(template())
    env=build_environment(root,dict(check.audit.baseline.ENV,CGO_ENABLED='1'))
    subprocess.run(['go','test','-c','-race','-trimpath','-p','2','-mod=readonly','-o',
                    str(root/'replay.test'),name],cwd=tree,env=env,check=True,timeout=600)


def first(observations,blocked):
    for r in observations:
        if r['Signal'] and r['At'] not in blocked:
            return dict(kind=r['Signal'],at=r['At'],limit=r['Limit'])


def compare(root,data):
    base=json.loads((DOC/'rerun.json').read_bytes())
    bars,clocks=refresh.series(DOC)
    trades=check.audit.read('trades.json')['cases']
    groups=dict(full=bars,overlap=[],withoutManualOnly=[],auto=[],withoutAnyManual=[],withoutAnyUncertain=[])
    exceptions=[]
    for t,seq,c,w in zip(trades,bars,clocks,data['windows'],strict=True):
        ensure(t['index']==w['index']==c['index'] and w['possible']==len(c['overlap']),'clock drift')
        modes={v['bar']:v['modes'] for v in w['otherMinutes']}
        ensure(len(modes)==len(w['otherMinutes']) and all(v['bar'] in c['overlap'] and
               refresh.at(seq[v['bar']][0])==refresh.at(v['at']) for v in w['otherMinutes']),'unmatched mode')
        exceptions.append({refresh.at(seq[i][0]):m for i,m in modes.items()})
        for name,omit in [
            ('overlap',set()),
            ('withoutManualOnly',{i for i,m in modes.items() if m==['manual']}),
            ('auto',{i for i,m in modes.items() if 'auto' not in m}),
            ('withoutAnyManual',{i for i,m in modes.items() if 'manual' in m}),
            ('withoutAnyUncertain',set(modes)),
        ]:
            groups[name].append([seq[i] for i in c['overlap'] if i not in omit])
        ensure(len(groups['auto'][-1])==w['auto'],'auto coverage')
    report=dict(minutes={k:sum(map(len,v)) for k,v in groups.items()},models={},bookCoverage=None,
                executionAuthorized=False,validatedOOS=False)
    for label in ('last','bid'):
        models={}
        for name,series in groups.items():
            rows=check.run(root,trades,series,label=='bid')
            notes=[row.pop('Observations') for row in rows]
            digest=sha256(json.dumps(rows,sort_keys=True).encode()).hexdigest()
            if name in ('full','overlap'):
                ensure(base['comparison'][label][name]['digest']==digest,'different baseline')
            signals=[check.signal(r) for r in rows]
            if name=='full':
                reference=signals
            entry=dict(digest=digest,signals=signals,changed=[i+1 for i,(a,b) in enumerate(zip(reference,signals,strict=True)) if a!=b])
            detail=[]
            for t,obs,seq,exc,sig in zip(trades,notes,series,exceptions,signals,strict=True):
                ensure(first(obs,set())==sig,'signal mismatch')
                peak=D(0)
                for o,b in zip(obs,seq,strict=True):
                    at=refresh.at(o['At'])
                    peak=max(peak,D(b[1]))
                    bid,limit=check.prices(D(b[2]),D(t['tick']),label=='bid')
                    ensure(at==refresh.at(b[0]) and D(str(o['Peak']))==peak and D(str(o['Bid']))==bid and
                           D(str(o['Limit']))==limit and abs(check.net(t,limit)-D(str(o['Net'])))<D('1e-7'),'observation')
                    if at in exc:
                        detail.append(dict(index=t['index'],modes=exc[at],at=at.isoformat(),lock=o['Lock'],
                                           rescue=o['Rescue'],signal=o['Signal'],bid=bid,limit=limit,
                                           netRub=check.net(t,limit),peak=peak))
            if name in ('full','overlap'):
                ensure(len(detail)==sum(map(len,exceptions)),'missing mode observations')
                entry['exceptions']=detail
                # Keep peak and recovery state intact while suppressing the action.
                for key,block in [('manual',lambda m:'manual' in m),('any',lambda m:bool(m))]:
                    allowed=[first(obs,{o['At'] for o in obs if block(exc.get(refresh.at(o['At']),[]))})
                             for obs,exc in zip(notes,exceptions,strict=True)]
                    entry[key+'BlockedChanges']=[i+1 for i,(a,b) in enumerate(zip(allowed,signals,strict=True)) if a!=b]
            models[name]=entry
            print(label,name,report['minutes'][name],entry['changed'],sum(bool(x['signal']) for x in detail),flush=True)
        report['models'][label]=models
    return report


def interrupt(*_):
    raise KeyboardInterrupt


if __name__=='__main__':
    for sig in (signal.SIGHUP,signal.SIGTERM): signal.signal(sig,interrupt)
    data=json.loads(Path(sys.argv[1]).read_bytes())
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-dispatch.') as d:
        root=Path(d)
        ensure(shutil.disk_usage(root).free>6*2**30,'space')
        build(root)
        result=compare(root,data)
    ensure(not root.exists(),'temporary files remain')
    refresh.write(Path(sys.argv[2]),result)
