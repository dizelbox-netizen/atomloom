"""Offline comparison of pending-sale state handling in the frozen shared portfolio."""
from pathlib import Path
import os
import shutil
import sys
import tempfile
from unittest.mock import patch

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/'protection_cycle'))
sys.path.insert(0,str(HERE))
import partial
from partial import audit,study,replace,ensure,file_digest,EV,write
from experiment import compiler
DATA=EV/'pending-observation-2026-12-20'
PREV=EV/'protection-cycle-2026-12-20'
PROTOCOL='9ef44c164b326a3419457905a5e058db2f14d1024c76eac074a217145bc26899'


def install(src,relax):
    (partial.install if relax else compiler.install)(src)
    fm=src/'internal/formulamarket'
    for stem in ['pending','pending_test']:
        shutil.copyfile(HERE/(stem+'.go.in'),fm/(stem+'.go'))
    p=fm/'pullback.go'
    tag='type protectionTrace struct {'
    p.write_text(replace(p.read_text(),tag,tag+'\n Pending []pendingObservation `json:",omitempty"`'))
    p=fm/'minute_screen.go'
    tag='if !decisionDue || !account.orderAt.IsZero() {'
    code=replace(p.read_text(),tag,'''if !dailyFormula && !account.orderAt.IsZero() && account.probe.pending.IsPositive() {
            if err:=account.watchPending(i,at,execution); err!=nil {return MinuteScore{},err}
        }
        '''+tag)
    ensure(code.index('if err := account.fill(')<code.index('account.watchPending('),'fill first')
    p.write_text(code)
    script=src/'tools/formula_search/build.sh'
    # Require a positive test match inside the same overlaid build.
    code=script.read_text()
    tests=[s for s in code.splitlines() if 'go test' in s and 'TestReplayProtection|' in s]
    ensure(len(tests)==1,'overlay test command changed')
    cmd=tests[0]
    script.write_text(replace(code,cmd,cmd.replace('go test ','go test -v ')+
                             ''' > "$work/pending-tests" || { cat "$work/pending-tests"; exit 1; }
grep -q '^--- PASS: TestReplayProtectionWhilePending ' "$work/pending-tests"'''))


def prepare(w):
    ensure(__debug__ and file_digest(DATA/'PROTOCOL.md')==PROTOCOL,'protocol changed')
    with patch.object(study,'install',partial.install):
        study.prepare(w)
    run_variants(w)


def run_variants(w):
    os.environ.update(study.ENV)
    compiler.validated=w/'src'
    meta=study.read(EV/'reentry-2026-12-16/build.json')['build']
    base=compiler.prior.build.base
    for mode in ('observed','both'):
        with patch.object(base.reentry_overlay,'install',lambda src:install(src,mode=='both')):
            base.expanded_build.build(meta['tag'],meta['release'],w/('bin-'+mode),
                entry_study=True,pullback=True,reentry=True)
    exes=dict(baseline=w/'compare/bin/reentry',partial=w/'variant/reentry',
              observed=w/'bin-observed/reentry',both=w/'bin-both/reentry')
    ensure(len(set(map(file_digest,exes.values())))==4,'identical programs')
    for name,exe in exes.items():
        study.run(w,name,exe)
        if name in ('observed','both'):
            study.run(w,name+'-repeat',exe)


if __name__=='__main__':
    os.umask(0o077)
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-decline.') as d:
        prepare(Path(d))
        from pending_comparison import results
        write(Path(sys.argv[1]),results(Path(d)))
