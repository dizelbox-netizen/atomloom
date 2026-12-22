"""Study just the trend condition, with the same execution model and entry priority."""
import sys
from pathlib import Path
import os, shutil

sys.path.insert(0, str(Path(__file__).resolve().parent))
from baseline import HERE, DOC, workspace, ensure, study, trial, compiler, capture

PROTOCOL = 'dcf219641bce19450fc93ef4039973c6f1c1e32c302a14105f1b9aa8413616b2'


def install(src):
    compiler.install(src)
    fm = src/'internal/formulamarket'
    for name in ('trend.go', 'trend_test.go'):
        shutil.copyfile(HERE/(name+'.in'), fm/('before_'+name))
    p = fm/'reentry.go'
    code = study.replace(p.read_text(), 'reason:=r.history.reason(r.mode,key,at,r.exits[key.symbol],bars)',
        '''reason:=r.history.reason(r.mode,key,at,r.exits[key.symbol],bars)
        if reason=="" && r.mode=="active" {
            if _,ok:=beforeTrend(at,bars); !ok {reason="sma20"}
        }''')
    p.write_text(code)


def build(root):
    ensure(study.file_digest(DOC/'PROTOCOL.md') == PROTOCOL, 'protocol changed')
    for part in study.sim.PERIODS:
        rec = study.fetch(root/'baseline',trial.ASSIGNMENTS,part)
        ensure(rec['sha'] == trial.CONTROL[part], 'baseline changed')
    os.environ.update(study.ENV)
    compiler.validated = root/'verified/source'
    base = compiler.prior.build.base
    base.reentry_overlay.install = install
    meta = study.read(study.EV/'reentry-2026-12-16/build.json')['build']
    dst = root/'filtered'
    base.expanded_build.build(meta['tag'],meta['release'],dst,entry_study=True,pullback=True,reentry=True)
    print('Собран симулятор с проверкой SMA20.', flush=True)
    return dst/'reentry'


if __name__ == '__main__':
    root = workspace()
    exe = build(root)
    for label in ('filtered_run','repeat'):
        study.run(root, label, exe)
    for part in study.sim.PERIODS:
        ensure(study.fetch(root/'filtered_run',trial.ASSIGNMENTS,part) ==
               study.fetch(root/'repeat',trial.ASSIGNMENTS,part), 'results changed')
    print('Повтор симуляции совпал.',flush=True)
