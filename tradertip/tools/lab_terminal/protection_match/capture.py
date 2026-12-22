"""Reproduce all six frozen receipts and retain only data for the paired comparison."""
from pathlib import Path
from copy import deepcopy
import gzip,json,os,runpy,shutil,sys

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/'proactive_week'))
import experiment as study
import audit_defense as audit
from experiment import EV,trial,ensure,compiler,file_digest,read,stage,pack,sha
weak=runpy.run_path(str(HERE.parent/'protection_weak/study.py'))
ap=audit.ap
DOC=EV/'protection-match-2026-12-21'
PROTOCOL='329664bd26311614bde01046ab52a12803224c4ba6ddacde95a69638692ddfb9'
MODES=('baseline','weak','persistent')
SAVE=['Ticker','strategyID','Entry','Shares','KnownAt','Price','CommissionRub','RealizedNetRub',
      'SourceMinute','EligibleAt','MinuteVolume','CandleOpen','Tick','Lot','DataSHA256']


def pins():
    result={}
    for label,file in [('weak','protection-weak-2026-12-20/results.json'),('persistent','proactive-week-2026-12-20/defense.json')]:
        data=read(EV/file)
        ensure(not data['passed'] and data['selection']==trial.ASSIGNMENTS and len(data['results'])==8,'original comparison')
        for row in data['results']:
            part=row['period']
            ensure(row['baselineSHA']==trial.CONTROL[part],'old control')
            ensure(result.setdefault((label,part),row['sha'])==row['sha'],'receipts')
    return {**result,**{('baseline',part):pin for part,pin in trial.CONTROL.items()}}


def compile_version(work,label):
    ensure(shutil.disk_usage(work).free>5*2**30,'disk reserve')
    dst=work/('compare/bin' if label=='baseline' else 'bin-'+label)
    base=compiler.prior.build.base
    base.reentry_overlay.install={'baseline':compiler.install,'persistent':study.install,'weak':weak['install']}[label]
    meta=read(EV/'reentry-2026-12-16/build.json')['build']
    base.expanded_build.build(meta['tag'],meta['release'],dst,entry_study=True,pullback=True,reentry=True)
    return dst/'reentry'


def build(work):
    ensure(__debug__ and file_digest(DOC/'PROTOCOL.md')==PROTOCOL and not work.is_relative_to(study.ROOT),'detached inputs')
    expected=pins()
    os.environ.update(study.ENV)
    # Reuse only this invocation's disposable cache across the three builds.
    builder=compiler.prior.build.base.expanded_build
    original=builder.run_path
    def shared(path):
        ns=original(path)
        ensure(Path(path).resolve()==study.ROOT/'tools/clean_build.py','builder helper')
        def cache(base,env):
            ensure(Path(base).resolve().is_relative_to(work) and Path(env['GOCACHE'])==work/'cache'
                   and Path(env['GOTMPDIR'])==work/'go-tmp' and Path(env['TMPDIR']).resolve()==work/'tmp','cache isolation')
            return env
        return dict(ns,build_environment=cache)
    builder.run_path=shared
    compiler.validated=stage(work/'verified')
    for label in MODES:
        exe=compile_version(work,label)
        print('Собран',label,flush=True)
        study.run(work,label,exe)
        for part in study.sim.PERIODS:
            rec=study.fetch(work/label,trial.ASSIGNMENTS,part)
            ensure(rec['sha']==expected[label,part],'prior full receipt differs')
        if label!='baseline':
            shutil.rmtree(exe.parent)


def collect(work):
    cases,manifest=trial.plan(work/'compare')
    sel=cases['control']
    expected=pins()
    roster=set(study.st.pairs(sel))
    ensure(len(roster)==93 and manifest['selection']['control']==trial.ASSIGNMENTS,'assignments')
    programs={'baseline':ap.verify_trace,'weak':weak['verify_signal'](),'persistent':audit.verifier()}
    result=[]
    for part in study.sim.PERIODS:
        minutes=ap.a.ledger.minute_pins(part,sel)
        for label in MODES:
            rec=study.fetch(work/label,trial.ASSIGNMENTS,part)
            ensure(rec['sha']==expected[label,part],'receipt')
            data=deepcopy(rec['data'])
            for run in data['Runs']:
                ensure(run['ReplayBudget'].pop('Pullback')=='limit' and run['ReplayBudget'].pop('Retry')=='active','policy')
            ap.a.ledger.audit(data,sel,part)
            for run in rec['data']['Runs']:
                for cost in study.sim.COSTS:
                    signals=[]
                    _,positions=programs[label](run,part,'active',cost,minutes,signals)
                    arm=ap.a.ledger.arm(run,cost)
                    ledger=ap.a.ledger.ledger(arm,roster,scenario=cost)
                    ensure(len(positions)==len(ledger['trades'])+bool(ledger['residual']),'position count')
                    fills=[{k:f[k] for k in SAVE} for f in arm['Fills']]
                    result.append(dict(mode=label,period=part,delay=run['Delay'],cost=cost,
                        pin=rec['sha'],total=arm['Formula']['NetRub'],closed=ledger['closedRub'],remaining=ledger['residualShares'],
                        fills=fills,signals=[{k:s[k] for k in ('ticker','number','opened','signal','kind','limit','result','known')} for s in signals]))
            print('Проверены минуты и исполнения',label,part,flush=True)
    return dict(protocol=PROTOCOL,selection=trial.ASSIGNMENTS,roster=sorted(roster),runs=result,
                executionAuthorized=False,validatedOOS=False,installed=False)


def save(work,dest):
    out=pack(collect(work))
    with (dest/'replay.json.gz').open('xb') as f:
        f.write(gzip.compress(out,mtime=0))
    print('Сохранено',sha(out),flush=True)


if __name__=='__main__':
    work=Path(os.environ['TT_BUILD_DIR'])
    ensure(shutil.disk_usage(work).free>6*2**30,'disk reserve')
    print(work,flush=True)
    build(work)
    save(work,Path(sys.argv[1]))
