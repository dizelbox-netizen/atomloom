"""Build only in the caller's disposable workspace, using its cache for both versions."""
from pathlib import Path
from unittest.mock import patch
import os
import shutil
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent/'protection_before'))
import variant
from variant import install as install_session
from baseline import capture, compiler, ensure, study, trial, workspace

DOC = study.EV/'protection-morning-2026-12-21'
PROTOCOL = 'de3de275f8881067faed710080593797d076426cc59b524ac8346d8365f82d93'


def install(tree):
    install_session(tree)
    fm = tree/'internal/formulamarket'
    for name in ('morning.go','morning_test.go'):
        shutil.copyfile(HERE/(name+'.in'), fm/name)
    path = fm/'minute_screen.go'
    replace = study.replace
    s = replace(path.read_text(), 'type minuteTape struct {', 'type minuteTape struct {\n morning []moex.Candle')
    s = replace(s, 'var bars, inside []moex.Candle', '''var bars, inside []moex.Candle
        var morning []moex.Candle
        if from.In(moscow).Hour()==10 && from.In(moscow).Minute()==0 {
            morning,err=rawdata.ReadCachedMinuteWindowView(ctx,data,ticker,day,from.Add(-10*time.Hour),from)
            if err!=nil {return minuteTape{},err.Error()}
        }''')
    for rows in ('inside','grid'):
        needle = 'evidence: pin, rows: '+rows+', lot: lot'
        s = replace(s, needle, needle+', morning: morning')
    s = replace(s,'price.InexactFloat64(),instrument.rows[:i+1:i+1])',
                'price.InexactFloat64(),instrument.rows[:i+1:i+1],instrument.morning)')
    path.write_text(s)
    path = fm/'reentry.go'
    s = replace(path.read_text(),'price float64,bars []moex.Candle)bool{',
                'price float64,bars []moex.Candle,morning []moex.Candle)bool{')
    path.write_text(replace(s,'beforeTrend(at,bars)','morningTrend(at,bars,morning)'))


def build(root):
    ensure(study.file_digest(DOC/'PROTOCOL.md') == PROTOCOL and __debug__, 'protocol')
    ensure(shutil.disk_usage(root).free > 5*2**30, 'disk reserve')
    os.environ.update(study.ENV)
    ensure(workspace()==root, 'unexpected cache')
    builder = compiler.prior.build.base.expanded_build
    # Reusing the baseline cache is safe only inside this single invocation.
    def reuse(path):
        ensure(Path(path).resolve()==study.ROOT/'tools/clean_build.py', 'unexpected helper')
        def private(base, env):
            ensure(Path(base).resolve().is_relative_to(root) and Path(env['GOCACHE'])==root/'cache'
                   and Path(env['GOTMPDIR'])==root/'go-tmp' and Path(env['TMPDIR']).resolve()==root/'tmp',
                   'cache outside workspace')
            return env
        return {'build_environment': private}

    with patch.object(builder,'run_path',reuse), patch.object(variant,'install',install):
        return variant.build(root)


def replay(root):
    exe = build(root)
    for label in ('filtered_run','repeat'):
        study.run(root,label,exe)
    for part in study.sim.PERIODS:
        ensure(study.fetch(root/'filtered_run',trial.ASSIGNMENTS,part) ==
               study.fetch(root/'repeat',trial.ASSIGNMENTS,part), 'different replay')


if __name__ == '__main__':
    replay(workspace())
