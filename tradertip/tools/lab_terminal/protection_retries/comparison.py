"""Rebuild the frozen historical account under two changes to signal dispatch only."""
from pathlib import Path
import os
import runpy
import shutil
import subprocess
import sys

HERE = Path(__file__).resolve().parent
fixed = runpy.run_path(str(HERE.parent/'protection_fixed/capture.py'))
study, compiler, trial, ensure, replace = (fixed[k] for k in ('study', 'compiler', 'trial', 'ensure', 'replace'))
DOC = study.EV/'protection-retries-2026-12-21'
PROTOCOL = '1d83e494ae4a449b74bb943418bb587e98d44d97fbd0f15752587752fa143b7c'
VARIANTS = {'first_only': 'seen', 'miss_first': '!seen'}


def workdir():
    work = Path(os.environ['TT_BUILD_DIR'])
    ensure(__debug__ and work.is_absolute() and work.name.startswith('build-') and
           Path(os.environ['GOCACHE']) == work/'cache' and not work.is_relative_to(study.ROOT), 'private cache')
    ensure(study.file_digest(DOC/'PROTOCOL.md') == PROTOCOL, 'changed protocol')
    ensure(shutil.disk_usage(work).free > 6*2**30, 'disk reserve')
    return work


def install(src, variant):
    compiler.install(src)
    file = src/'internal/formulamarket/pullback.go'
    s = replace(file.read_text(), 'type protectionTrace struct {', '''type protectionOffer struct {
        Ticker string
        Opened,At time.Time
        Omitted bool
        Limit decimal.Decimal
    }
    type protectionTrace struct {
        Offers []protectionOffer''')
    s = replace(s, 'type observedPullback struct {', 'type observedPullback struct {\n offeredOnce bool')
    # The probe is reset when the original code sees a different opening.
    # Observe the same prices before deciding to omit an otherwise eligible order.
    mark = 'if state!=profitlock.Triggered {'
    s = replace(s, mark, '''if a.retry.mode=="active" {
    seen:=t.offeredOnce
    t.offeredOnce=true
    omit:=''' + VARIANTS[variant] + '''
    t.trace.Offers=append(t.trace.Offers,protectionOffer{a.active.ticker,a.opened,at,omit,mark})
    if omit {return false,nil}
    }
    ''' + mark)
    file.write_text(s)


def build():
    work = workdir()
    fixed['baseline'](work)
    base = compiler.prior.build.base
    meta = study.read(study.EV/'reentry-2026-12-16/build.json')['build']
    for variant in VARIANTS:
        workdir()
        base.reentry_overlay.install = lambda src: install(src, variant)
        target = work/('bin-'+variant)
        base.expanded_build.build(meta['tag'], meta['release'], target, entry_study=True, pullback=True, reentry=True)
        for suffix in ('', '_again'):
            study.run(work, variant+suffix, target/'reentry')
        for period in study.sim.PERIODS:
            a = study.fetch(work/variant, trial.ASSIGNMENTS, period)
            b = study.fetch(work/(variant+'_again'), trial.ASSIGNMENTS, period)
            ensure(a == b, 'changed repeat')
        print('Повтор совпал', variant, flush=True)


if __name__ == '__main__':
    ensure(len(sys.argv) == 1, 'no arguments expected')
    build()
    subprocess.run([sys.executable,'-IB',str(HERE/'account.py')],check=True)
