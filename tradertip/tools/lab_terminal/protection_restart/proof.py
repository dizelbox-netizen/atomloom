"""Reproduce the stale post-toggle sales, then prove the corrected Sandbox restart behaviour."""
import json
from pathlib import Path
import re
import runpy
import shutil
import signal
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
PREVIOUS = runpy.run_path(str(HERE.parent/'protection_recovery/proof.py'))
reader = PREVIOUS['reader']
ensure, write = reader.ensure, reader.write
BEFORE = '^TestRestartProtection$/^(peak|rebound)_(control|reset_restart|off_restart|repeat|same_minute)$'
AFTER = '^Test(RestartProtection|ProtectionResetSettings)$'
MODES = 'control restart reset reset_restart off_restart earlier_reset unrelated repeat repeat_restart same_minute'.split()
PATHS = ('peak','rebound')


def outcomes(root, binary, pattern):
    profile = f'(version 1)(allow default)(deny network*)(deny file-write* (require-not (subpath "{root}")))'
    p = subprocess.run(['/usr/bin/sandbox-exec','-p',profile,str(binary),'-test.v','-test.run='+pattern,
                        '-test.timeout=5m'],cwd=root,text=True,capture_output=True,timeout=315,
                       env=dict(PATH='/usr/bin:/bin',GOMAXPROCS='2',TMPDIR=str(root)))
    log = p.stdout + p.stderr
    ensure(p.returncode == (1 if pattern == BEFORE else 0) and 'DATA RACE' not in log
           and '--- SKIP:' not in log and 'panic:' not in log, 'unexpected test status')
    return log


def previous(log):
    failed = sorted(re.findall(r'(?m)^\s*--- FAIL: (Test\S+) ',log))
    expected = ['TestRestartProtection']
    for reason, mode in [('minute counted twice','repeat'),('stale prices while off','off_restart'),
                         ('stale history caused a sale','reset_restart')]:
        ensure(log.count(reason)==2,'missing '+mode)
        expected.extend('TestRestartProtection/'+name+'_'+mode for name in PATHS)
    ensure(failed==sorted(expected) and len(passes(log))==4,'incorrect negative control')
    return failed[1:]


def passes(log):
    ok = re.findall(r'(?m)^\s*--- PASS: (Test\S+) ',log)
    ensure(len(set(ok))==len(ok),'duplicate test')
    return sorted(ok)


def extra_pattern():
    names = (HERE/'extra.list').read_text().split()
    suite = (HERE.parent/'protection_quotes/tests.list').read_text().split()
    ensure(names==sorted(set(names)) and len(names)==25 and not set(names).intersection(suite)
           and all(re.fullmatch('Test[A-Za-z0-9_]+',n) for n in names),'invalid test selection')
    return '^('+'|'.join(names)+')$'


def report(log, other, failures):
    ok, extra = passes(log), passes(other)
    names = (HERE/'extra.list').read_text().split()
    ensure('--- FAIL:' not in log+other and len(extra)==47 and
           [x for x in extra if '/' not in x]==names,'missing regression tests')
    settings = [x.split('/')[1] for x in ok if x.startswith('TestProtectionResetSettings/')]
    ensure(len(settings)==18 and len(ok)==40 and all(x in ok for x in failures)
           and [x for x in ok if '/' not in x]==['TestProtectionResetSettings','TestRestartProtection'],
           'missing settings checks')
    cases = {}
    rows = re.findall(r'(?m)^restart case (\w+) (\w+) (\d+) ([-.\d]+) (\d+) (\d+) (true|false)$',log)
    ensure(len(rows)==20 and {(p,m) for p,m,*_ in rows}=={(p,m) for p in PATHS for m in MODES},'missing path')
    for path,mode,n,cash,total,seen,restart in sorted(rows):
        key = path+'_'+mode
        closed = mode in ('control','restart','earlier_reset','unrelated','same_minute')
        expected = 2 if path=='peak' else 10
        amount = '2.99825000' if path=='peak' else '-1.34957500'
        reboot = mode not in ('control','reset','repeat')
        ensure('TestRestartProtection/'+key in ok and
               (int(n),cash,int(total),int(seen),restart=='true')==(
                   int(closed),amount if closed else '0.00000000',expected,
                   expected-int(mode=='off_restart'),reboot),'unexpected result '+key)
        cases[key] = dict(restart=reboot,expected=expected,evaluated=int(seen),sales=int(n),
                          realizedRub=cash if closed else None)
    return dict(stand='synthetic_sandbox_restarts',previousFailures=failures,functions=165+2+len(names),
                checks=670+len(ok)+len(extra),previousChecks=670,additionalChecks=len(extra),
                settingCases=settings,scenarios=cases,skipped=0,vet=True,race=True,
                installed=False,executionAuthorized=False,validatedOOS=False)


def full(root):
    ensure(shutil.disk_usage(root).free>6*2**30,'disk reserve')
    src = PREVIOUS['stage'](root)
    PREVIOUS['apply'](src,'account.patch')
    shutil.copyfile(HERE/'restart_test.go.in',src/'restart_test.go')
    env = reader.build_environment(root,reader.audit.baseline.ENV)
    binary = root/'guard.test'
    args = ['test','-c','-race','-trimpath','-ldflags=-s -w','-p','2','-mod=readonly','-o',str(binary),'.']
    reader.compile_offline(src,args,env)
    failures = previous(outcomes(root,binary,BEFORE))
    print('Воспроизведено сбоев',len(failures),flush=True)
    binary.unlink()
    subprocess.run(['git','apply','--whitespace=error',str(HERE/'activation.patch')],cwd=src,check=True)
    shutil.copyfile(HERE/'reset_test.go.in',src/'reset_test.go')
    reader.compile_offline(src,['vet','-p','2','-mod=readonly','.'],env)
    reader.compile_offline(src,args,env)
    checks = HERE.parents[2]/'docs/ui-audit/evidence/protection-recovery-2026-12-20/checks.json'
    prior = json.loads(checks.read_bytes())
    # This is a regression run of those 670 checks. The unrelated six historical
    # failures in the earlier receipt were captured by the preceding study.
    ensure(PREVIOUS['verify'](root,binary,prior['previousFailures'])==prior,'previous outcomes changed')
    print('Сверены предыдущие проверки',prior['checks'],flush=True)
    extra = outcomes(root,binary,extra_pattern())
    return report(outcomes(root,binary,AFTER),extra,failures)


if __name__=='__main__':
    for sig in (signal.SIGHUP,signal.SIGTERM):
        signal.signal(sig,PREVIOUS['PREVIOUS']['interrupt'])
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-restart.') as folder:
        result = full(Path(folder))
    ensure(not Path(folder).exists(),'build directory remains')
    write(Path(sys.argv[1])/'checks.json',result)
    print('Проверок с детектором гонок',result['checks'])
