"""Private observation and formula-only account, using one disposable Go cache."""
from copy import deepcopy
import os
from pathlib import Path
import shutil
import sys
from unittest.mock import patch

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/'protection_before'))
from baseline import ap, compiler, capture, ensure, study, trial, workspace

DOC=study.EV/'protection-pair-2026-12-21'
PROTOCOL='eae2531478169979b65e6b577fdeed7e623af860202c9c93f6c50a318807226e'
PAUSE='8625b21d6563db8fa4a46f03ef2d448a72bc4925e498ee9f4e7fe97d98cfbd39'
MODES=('paired','formula','pause')


def install(tree,mode):
    compiler.install(tree)
    folder=tree/'internal/formulamarket'
    screen=folder/'minute_screen.go'
    s=screen.read_text()
    if mode=='formula':
        s=study.replace(s,'if held && account.probe.trace!=nil && account.structurePosition==nil {',
                        'if held && account.probe.trace!=nil && account.structurePosition==nil && account.retry.mode!="active" {')
    else:
        ensure(mode in ('paired','pause'),'mode')
        for name in ('pair.go','pair_test.go'):
            shutil.copyfile(HERE/(name+'.in'),folder/name)
        path=folder/'pullback.go'
        path.write_text(study.replace(path.read_text(),'type protectionTrace struct {',
            'type protectionTrace struct {\n Pairs []*pairResult\n holding []*pairPosition'))
        s=study.replace(s,'a.quantity, a.opened = qty, at','a.quantity, a.opened = qty, at\n a.pairStart()')
        s=study.replace(s,'if !decisionDue || !account.orderAt.IsZero() {',
             '''if err:=account.probe.trace.pairStep(day,instruments,i,at,execution,exitDelay,p);err!=nil{return MinuteScore{},err}
             if !decisionDue || !account.orderAt.IsZero() {''')
        if mode=='pause':
            # Only inspect the status of the copy as of this minute. The
            # execution of an existing sale always goes first.
            s=study.replace(s,'held := account.quantity > 0','''held := account.quantity > 0
                if !held && account.probe.trace!=nil && len(account.probe.trace.holding)>0 {continue}''')
    screen.write_text(s)


def build(work,mode):
    ensure(__debug__ and study.file_digest(DOC/'PROTOCOL.md')==PROTOCOL,'protocol')
    if mode=='pause':
        ensure(study.file_digest(DOC/'PAUSE.md')==PAUSE,'pause protocol')
    ensure(shutil.disk_usage(work).free>5*2**30,'reserve')
    os.environ.update(study.ENV)
    ensure(workspace()==work,'cache')
    for part in study.sim.PERIODS:
        ensure(study.fetch(work/'baseline',trial.ASSIGNMENTS,part)['sha']==trial.CONTROL[part],'control')
    compiler.validated=work/'verified/source'
    base=compiler.prior.build.base
    meta=study.read(study.EV/'reentry-2026-12-16/build.json')['build']
    dest=work/(mode+'_bin')

    def reuse(path):
        ensure(Path(path).resolve()==study.ROOT/'tools/clean_build.py','helper')
        def cache(folder,env):
            ensure(Path(folder).resolve().is_relative_to(work) and Path(env['GOCACHE'])==work/'cache'
                   and Path(env['GOTMPDIR'])==work/'go-tmp' and Path(env['TMPDIR']).resolve()==work/'tmp','isolation')
            return env
        return {'build_environment':cache}

    with patch.object(base.expanded_build,'run_path',reuse),patch.object(base.reentry_overlay,'install',lambda src:install(src,mode)):
        base.expanded_build.build(meta['tag'],meta['release'],dest,entry_study=True,pullback=True,reentry=True)
    return dest/'reentry'


def verify(work,mode,label):
    records=[]
    for part in study.sim.PERIODS:
        rec=study.fetch(work/label,trial.ASSIGNMENTS,part)
        body=deepcopy(rec['data'])
        if mode in ('paired','pause'):
            for r in body['Runs']:
                for cost in study.sim.COSTS:
                    pairs=r['EntryBudgetCounts'][cost]['formula']['Trace'].pop('Pairs')
                    arm=ap.a.ledger.arm(r,cost)
                    ensure(len(pairs)==arm['Formula']['Entries'],'incomplete paired observations')
            if mode=='paired':
                ensure(study.sha(study.pack(body))==trial.CONTROL[part] and
                       body==study.fetch(work/'baseline',trial.ASSIGNMENTS,part)['data'],'control drift')
        else:
            for r in body['Runs']:
                for cost in study.sim.COSTS:
                    b=r['EntryBudgetCounts'][cost]['formula']
                    ensure(not b['Trace']['Events'] and not b['Retry']['Protected'],'protection enabled')
        records.append(rec['sha'])
    return records


def simulate(work,mode):
    exe=build(work,mode)
    print('Собран',mode,flush=True)
    results=[]
    for label in (mode,mode+'_again'):
        study.run(work,label,exe)
        results.append(verify(work,mode,label))
    ensure(results[0]==results[1],'different receipts')
    print('Оба повтора совпали',mode,flush=True)


if __name__=='__main__':
    ensure(len(sys.argv)==2 and sys.argv[1] in MODES,'usage')
    simulate(workspace(),sys.argv[1])
