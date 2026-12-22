"""Exercise two simultaneous partial sales across the startup read boundary."""
import json
import signal
from pathlib import Path
import re
import runpy
import shutil
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
q = runpy.run_path(str(HERE.parent/'protection_cancel/proof.py'))
stage, prev, ensure = q['stage'], q['prev'], q['ensure']
PATCH = '94006ae98dccfd829fa23204192792f80fb820013bff4cf0fc8ba90dfea691f0'
POINTS = ('timeout', 'cancel', 'crash', 'complete')
REPLIES = ('staleA', 'staleB', 'both', 'price', 'commission', 'missing', 'agree', 'later', 'retry')


def key(row):
    return row['Point'], row['Reply']


def check(rows, early):
    cases = {key(row): row for row in rows}
    expected = {(p,r) for p in POINTS for r in REPLIES} | {('write','none'),('invalid','none')}
    ensure(set(cases) == expected and len(rows) == 38, 'case set')
    for (point, reply), row in cases.items():
        progressed = early or point == 'complete'
        invalid = point in ('write', 'invalid')
        present = progressed and not invalid
        def matches(name, want):
            ensure(row[name] == want, f'{point}/{reply} {name}: {row[name]} vs {want}')
        matches('Positions', int(point!='invalid' and not (point=='write' and early)))
        matches('Reads', 2 if point=='complete' else 0)
        matches('Reservations', [1,1])
        matches('Floors', [3,4] if present else [0,0])
        matches('Denied', [1,1] if present or invalid else [0,0])
        bad = [reply in ('staleA','both','price','commission','missing'), reply in ('staleB','both')]
        hold = [int(invalid or present and v) for v in bad]
        matches('FinalDenied', hold)
        matches('FinalReservations', hold)
        matches('FinalFloors', [int(present)*n*(i+3) for i,n in enumerate(hold)])
        a = 5 if reply=='later' else 2 if reply in ('staleA','both') else 3
        b = 3 if reply in ('staleB','both') else 4
        shares = [2 if h else n for n,h in zip((a,b),hold)]
        matches('JournalShares', shares)
        matches('NetShares', [6-n for n in shares])
        matches('Deltas', [1+int(n>2) for n in shares])


def run_version(root, env, early):
    ensure(shutil.disk_usage(root).free > 4.4*2**30,'disk reserve')
    with tempfile.TemporaryDirectory(dir=root, prefix='check-') as folder:
        d = Path(folder)
        src = stage.stage(d/'archive')
        def apply(path, digest):
            subprocess.run(['git','apply','--whitespace=error','-'],cwd=src,
                           input=stage.checked(path,digest),check=True)
        apply(q['HERE']/'progress.patch', q['PATCH'])
        identity, code = q['versions']()['fresh']
        ensure(q['source_id'](prev['inventory'](src)) == identity, 'base source')
        if early:
            apply(HERE/'early.patch', PATCH)
            identity = q['source_id'](prev['inventory'](src))
        program = prev['compile_program'](src,env,d/'offline.dashboard')
        if not early:
            ensure(program == code, 'base binary')
        q['fixture'](src,'fresh')
        (src/'window_test.go').write_bytes((HERE/'window_test.go.in').read_bytes())
        files = {f for part in q['ORDER_SUITE'] for f in src.glob('engine_'+part+'_test.go')}
        names = sorted(test for f in files for test in re.findall(r'^func (Test\w+)\(',f.read_text(),re.M))
        ensure(len(names)==len(set(names))==202, 'suite')
        names += ['TestStartupListWitness','TestListedProgressRestart','TestListedProgressShape','TestAdvanceWindow']
        binary = d/'checks.test'
        prev['build_tests'](src,env,binary)
        print('Built', 'early' if early else 'prior', flush=True)
        test = d/'test'
        test.mkdir()
        pattern = '^('+'|'.join(names)+')$'
        log = prev['run_test'](binary,test,pattern,program,write=True)
        passed = prev['passes'](log)
        ensure(len(passed)==377+36+39 and set(names)=={s for s in passed if '/' not in s},'test set')
        rows = [json.loads(s[7:]) for s in log.splitlines() if s.startswith('window ')]
        check(rows,early)
        result = dict(source=identity,program=program,tests=len(passed),windows=rows)
    ensure(not Path(folder).exists(), 'version workspace retained')
    return result


def verify(root,env):
    ensure(shutil.disk_usage(root).free > 5*2**30,'disk reserve')
    versions = {label:run_version(root,env,early) for label,early in (('prior',False),('early',True))}
    return dict(source=stage.SOURCE_ARCHIVE,progress=q['PATCH'],early=PATCH,
                fixture=stage.digest((HERE/'window_test.go.in').read_bytes()),
                versions=versions,installed=False,race=True,vet=True)


def main(dest):
    if shutil.disk_usage('/private/tmp').free < 6*2**30:
        raise ValueError('disk reserve')
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-early-') as folder:
        root = Path(folder)
        env = q['co']['candidate']['build_environment'](root,dict(prev['reader'].audit.baseline.ENV,
            CGO_ENABLED='1',GOENV='off',GOAUTH='off',GOWORK='off',GOPROXY='off',GOTOOLCHAIN='local'))
        result = verify(root,env)
    ensure(not Path(folder).exists(),'build directory retained')
    prev['write'](dest/'checks.json',result)


if __name__=='__main__':
    if len(sys.argv) != 2:
        sys.exit('usage: proof.py OUTPUT_DIRECTORY')
    for sig in (signal.SIGHUP, signal.SIGTERM):
        signal.signal(sig, q['co']['candidate']['proof']['PREVIOUS']['PREVIOUS']['interrupt'])
    main(Path(sys.argv[1]))
