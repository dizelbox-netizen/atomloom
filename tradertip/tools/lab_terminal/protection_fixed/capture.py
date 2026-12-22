"""Offline observation on the frozen shared account. Every order is hypothetical."""
from pathlib import Path
import gzip, json, os, runpy, shutil, sys, subprocess
HERE=Path(__file__).resolve().parent
match=runpy.run_path(str(HERE.parent/'protection_match/capture.py'))
study,compiler,ap,EV,trial=(match[k] for k in ('study','compiler','ap','EV','trial'))
ensure,sha,pack,replace=study.ensure,study.sha,study.pack,study.replace
DOC=EV/'protection-fixed-2026-12-21'
PROTOCOL='f4ab4cb7dd0ec60106d9c0d090e45799bd8cb25e784c216b542eb63de89392e4'


def baseline(work):
    ensure(__debug__ and study.file_digest(DOC/'PROTOCOL.md')==PROTOCOL,'protocol')
    match['build'].__globals__['MODES']=('baseline',)
    match['build'](work)
    ensure(study.file_digest(work/'compare/bin/reentry')==trial.base.PROGRAM,'unexpected baseline')


def install(tree):
    compiler.install(tree)
    fm=tree/'internal/formulamarket'
    shutil.copyfile(study.HERE/'persistent.go.in',tree/'internal/proactive/rescue/persistent.go')
    shutil.copyfile(HERE/'observer.go.in',fm/'fixed_observer.go')
    path=fm/'pullback.go'
    s=replace(path.read_text(),'type protectionTrace struct {','type protectionTrace struct {\n Fixed []*fixedPosition')
    s=replace(s,'kind,d=t.causal.observe(a.retry.mode,a.opened,at,rescue.Quote{','prior:=t.causal.series\n quote:=rescue.Quote{')
    s=replace(s,'Floor:.001,Steps:1})','''Floor:.001,Steps:1}
        kind,d=t.causal.observe(a.retry.mode,a.opened,at,quote)
        a.fixedObserve(at,delay,end,prior,quote,d,mark,kind!="" || state==profitlock.Triggered)''')
    path.write_text(s)
    path=fm/'minute_screen.go'
    s=replace(path.read_text(),'a.quantity, a.opened = qty, at','a.quantity, a.opened = qty, at\n a.fixedOpen(x)')
    s=replace(s,'for i, clockRow := range clockRows {','''if !dividend.IsZero() && account.probe.trace!=nil && account.retry.mode=="active" {
            p:=account.fixedRow()
            p.Accruals=append(p.Accruals,fixedPayment{day,dividend})
        }
        for i, clockRow := range clockRows {''')
    s=replace(s,'fillDue := account.active != nil','''if err:=account.fixedSettle(i,at,execution);err!=nil{return MinuteScore{},err}
        fillDue := account.active != nil''')
    s=replace(s,'delay := exitDelay','''if held {account.fixedPriority(at)}
            delay := exitDelay''')
    s=replace(s,'result.MarkedNetRub = &net','''if fixed:=account.fixedRow();fixed!=nil{
            fixed.Mark=account.lastMark
            fixed.MarkDay=day
        }
        result.MarkedNetRub = &net''')
    path.write_text(s)
    subprocess.run(['gofmt','-w',str(fm/'fixed_observer.go')],check=True)


def variant(work):
    compiler.validated=work/'verified/source'
    base=compiler.prior.build.base
    base.reentry_overlay.install=install
    meta=study.read(EV/'reentry-2026-12-16/build.json')['build']
    dst=work/'instrumented'
    base.expanded_build.build(meta['tag'],meta['release'],dst,entry_study=True,pullback=True,reentry=True)
    return dst/'reentry'


def result(work,label):
    snapshots=[]
    for part in study.sim.PERIODS:
        r=study.fetch(work/label,trial.ASSIGNMENTS,part)
        body=r['data']
        for run in body['Runs']:
            for cost in study.sim.COSTS:
                trace=run['EntryBudgetCounts'][cost]['formula']['Trace']
                rows=trace.pop('Fixed')
                native=ap.a.ledger.arm(run,cost)
                ensure(len(rows)==len([x for x in native['Fills'] if x['Entry']]),'missing entries')
                snapshots.append(dict(period=part,delay=run['Delay'],cost=cost,receipt=trial.CONTROL[part],
                    observedReceipt=r['sha'],positions=rows))
        ensure(sha(pack(body))==trial.CONTROL[part],'original decisions changed')
        ensure(body==study.fetch(work/'baseline',trial.ASSIGNMENTS,part)['data'],'control mismatch')
    return dict(protocol=PROTOCOL,selection=trial.ASSIGNMENTS,program=study.file_digest(work/'instrumented/reentry'),
                readOnly=True,executionAuthorized=False,installed=False,validatedOOS=False,runs=snapshots)


def repeat(work,exe):
    observed=[]
    for label in ('fixed','repeat'):
        study.run(work,label,exe)
        observed.append(pack(result(work,label)))
    ensure(observed[0]==observed[1],'different observations')
    return observed[0]


def dated_terms(work,dest):
    source=work/'verified/source'
    helper=EV/'weekly-selection-2026-12-16/terms.go.txt'
    ensure(study.file_digest(helper)=='1d7a4f80050ab329cc7e0966f43dd6693a61d601c32bf20720af46fd4a89b4aa','archive reader')
    ensure(Path(study.ENV['GOCACHE'])==work/'cache' and source.resolve().is_relative_to(work),'private archive reader')
    sel=study.read(work/'baseline'/(trial.ASSIGNMENTS+'.selection.json'))
    ensure(sha(pack(sel))==trial.ASSIGNMENTS,'calendar selection')
    binary=work/'dated_terms'
    script=source/'dated_terms.go'
    with script.open('xb') as f:
        f.write(helper.read_bytes())
    try:
        subprocess.run(['go','build','-p','2','-mod=readonly','-buildvcs=false','-trimpath','-o',
                        str(binary),script.name],cwd=source,env=study.ENV,check=True)
        terms=ap.a.load_terms(binary,sel)
    finally:
        script.unlink()
        binary.unlink(missing_ok=True)
    data=pack(terms)
    with (dest/'terms.json.gz').open('xb') as out:
        out.write(gzip.compress(data,mtime=0))
    print('Справочник по датам',len(terms),sha(data),flush=True)


def save(dest,data):
    with (dest/'observations.json.gz').open('xb') as out:
        out.write(gzip.compress(data,mtime=0))
    print('Сохранены наблюдения по восьми сценариям',sha(data),flush=True)


if __name__=='__main__':
    root=Path(os.environ['TT_BUILD_DIR'])
    print(root,flush=True)
    baseline(root)
    exe=variant(root)
    dated_terms(root,Path(sys.argv[1]))
    save(Path(sys.argv[1]),repeat(root,exe))
