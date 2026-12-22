"""Compare the previous and fixed account read on the same frozen Sandbox source."""
from pathlib import Path
import re
import runpy
import shutil
import signal
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
PREVIOUS = runpy.run_path(str(HERE.parent/'protection_settlement/proof.py'))
reader = PREVIOUS['reader']
ensure, write = reader.ensure, reader.write
BUDGET = 'TestLabAccountRetryBudget'
CYCLE = 'TestNativeAccountInterruption'
SHORT = '^('+BUDGET+'|'+CYCLE+')$/^(hint|wrapped|mixed|nested|too_late)$'
ALL = '^('+BUDGET+'|'+CYCLE+')$'


def apply(src, name):
    subprocess.run(['git', 'apply', '--whitespace=error', str(HERE/name)], cwd=src, check=True)


def stage(root):
    src = PREVIOUS['stage'](root)
    for name in ('fixture.patch', 'cash.patch'):
        apply(src, name)
    for template, name in [('delay_test', 'delay_test'), ('interruption_test','interruption_test'),
                           ('recovery','protection_cash_recovery')]:
        shutil.copyfile(HERE/(template+'.go.in'), src/(name+'.go'))
    return src


def run(root, binary, pattern):
    policy = f'(version 1)(allow default)(deny network*)(deny file-write* (require-not (subpath "{root}")))'
    p = subprocess.run(['/usr/bin/sandbox-exec', '-p', policy, str(binary), '-test.v',
                        '-test.run='+pattern, '-test.timeout=4m'], cwd=root, text=True,
                       capture_output=True, timeout=250, env=dict(PATH='/usr/bin:/bin',
                       GOMAXPROCS='2', TMPDIR=str(root)))
    output = p.stdout+p.stderr
    ensure(p.returncode == (1 if pattern == SHORT else 0) and 'INJECTED_GAP' not in output
           and '--- SKIP:' not in output and 'DATA RACE' not in output, 'unexpected test status')
    return output


def previous_failures(log):
    failed = sorted(re.findall(r'(?m)^\s*--- FAIL: (Test\S+/\S+) ', log))
    expected = [BUDGET+'/'+s for s in ('hint','mixed','nested','too_late','wrapped')] + [CYCLE+'/hint']
    ensure(failed == expected and log.count('wrong delay or budget') == 2 and
           log.count('unwanted reread') == 3 and log.count('unconfirmed retry') == 1,
           'failure not reproduced')
    return failed


def verify(root, binary, failures):
    baseline = PREVIOUS['suite'](root, binary)
    output = run(root, binary, ALL)
    passed = re.findall(r'(?m)^\s*--- PASS: (Test\S+) ', output)
    ensure('--- FAIL:' not in output and len(passed)==len(set(passed))==24 and
           sorted(s for s in passed if '/' not in s)==[BUDGET,CYCLE], 'new tests missing')
    checks = sorted(s.split('/')[1] for s in passed if s.startswith(BUDGET+'/'))
    ensure(len(checks)==18 and all(s in passed for s in failures), 'unfixed checks')
    rows = sorted(re.findall(r'(?m)^account scenario (\w+) (\d+) (\d+) (\d+) ([.\d]+) ([-.\d]+)$', output))
    ensure([x[0] for x in rows]==['hint','later','miss','retry'], 'missing account case')
    cases = {}
    for mode, total, seen, gaps, price, net in rows:
        miss = mode=='miss'
        ensure((int(total),int(seen),int(gaps)) == (10+int(miss),10,int(mode in ('miss','later'))),
               'coverage changed')
        ensure((price,net)==(('99.79000000','-1.54947500') if miss else ('99.83000000','-1.34957500')),
               'settlement changed')
        cases[mode] = dict(expected=int(total), evaluated=int(seen), failedCycles=int(gaps),
                           confirmedSales=1, exitRub=price, netRub=net,
                           scope='cash_only' if int(gaps) else 'runtime')
    groups = re.findall(r'(?m)^account rejected ([a-z_,]+)$',output)
    ensure(len(groups)==1 and len(set(groups[0].split(',')))==20, 'missing corruption checks')
    return dict(stand='synthetic_engine_cycles', previousFailures=failures,
                functions=baseline['functions']+2, checks=baseline['checks']+len(passed),
                accountChecks=checks, interruptions=cases, rejections=sorted(groups[0].split(',')),
                earlierRejections=len(baseline['rejections']), vet=True, race=True, skipped=0,
                installed=False, executionAuthorized=False, validatedOOS=False)


def full(root):
    ensure(shutil.disk_usage(root).free > 6*2**30, 'insufficient disk reserve')
    src = stage(root)
    env = reader.build_environment(root, reader.audit.baseline.ENV)
    binary = root/'guard.test'
    args = ['test','-c','-race','-trimpath','-ldflags=-s -w','-p','2',
            '-mod=readonly','-o',str(binary),'.']
    reader.compile_offline(src, args, env)
    failures = previous_failures(run(root, binary, SHORT))
    binary.unlink()
    apply(src, 'account.patch')
    reader.compile_offline(src, ['vet','-p','2','-mod=readonly','.'], env)
    reader.compile_offline(src, args, env)
    return verify(root, binary, failures)


if __name__ == '__main__':
    for sig in (signal.SIGHUP, signal.SIGTERM):
        signal.signal(sig, PREVIOUS['interrupt'])
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-recovery.') as tmp:
        root = Path(tmp)
        results = full(root)
    ensure(not root.exists(), 'working directory remains')
    write(Path(sys.argv[1])/'checks.json', results)
    print('Воспроизведено сбоев',len(results['previousFailures']),'проверок после исправления',results['checks'])
