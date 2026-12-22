"""Exercise the native Sandbox path without a service, broker connection or runtime data."""
from pathlib import Path
import re
import shutil
import signal
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / 'protection_fills'))
import reader
from reader import ensure, write

TEST = 'TestNativeLabSettlement'
MODES = ['falling', 'profit', 'rebound', 'stop']


def stage(root):
    src = reader.stage(root)
    for name in ('rebuy.patch', 'settlement.patch'):
        subprocess.run(['git', 'apply', '--whitespace=error', str(HERE/name)], cwd=src, check=True)
    shutil.copyfile(HERE/'native_test.go.in', src/'native_settlement_test.go')
    return src


def suite(root, binary):
    existing = (HERE.parent/'protection_quotes/tests.list').read_text().split()
    names = sorted(set(existing + ['TestLabCashGuard', 'TestCoverageOnSealedData', TEST]))
    ensure(all(re.fullmatch('Test[A-Za-z0-9_]+', s) for s in names), 'test name')
    policy = f'(version 1)(allow default)(deny network*)(deny file-write* (require-not (subpath "{root}")))'
    p = subprocess.run(['/usr/bin/sandbox-exec', '-p', policy, str(binary), '-test.v',
                        '-test.run=^('+'|'.join(names)+')$', '-test.timeout=5m'],
                       cwd=root, capture_output=True, text=True, timeout=320,
                       env=dict(PATH='/usr/bin:/bin', GOMAXPROCS='2', TMPDIR=str(root)))
    output = p.stdout + p.stderr
    errors = re.findall(r'(?m)^\s*--- (?:SKIP|FAIL): (Test[\w/]+)', output)
    ensure(p.returncode == 0 and not errors and 'DATA RACE' not in output,
           'test failure '+str(errors[:8]))
    passes = re.findall(r'(?m)^\s*--- PASS: (Test\S+) ', output)
    ensure(sorted(x for x in passes if '/' not in x) == names and len(set(passes)) == len(passes),
           'incomplete suite')
    native = sorted(x.split('/', 1)[1] for x in passes if x.startswith(TEST+'/'))
    ensure(native == MODES and len(passes) == 641+1+len(MODES), 'missing checks')
    for test, count in [('TestLabCashGuard', 29), ('TestCoverageOnSealedData', 28)]:
        ensure(sum(x.startswith(test+'/') for x in passes) == count, 'coverage changed')
    rows = re.findall(r'(?m)^cash verified (\w+) (\d+) (\d+) (\d+) (\d+) ([.\d]+) ([-.\d]+)$', output)
    ensure(sorted(rows) == [('profit', '1', '1', '1', '2', '0.50175000', '2.99825000'),
                            ('rebound', '1', '1', '1', '2', '0.49957500', '-1.34957500')],
           'unexpected cash or order count')
    results = {mode: dict(signals=int(a), attempts=int(b), successes=int(c), orderFills=int(d),
                          protectiveFills=1, commissionRub=cost, netRub=net)
               for mode, a, b, c, d, cost, net in sorted(rows)}
    neg = re.findall(r'(?m)^cash rejected (\w+) ([a-z_,]+)$', output)
    rejected = sorted(item for _, group in neg for item in group.split(','))
    ensure(sorted((mode, len(group.split(','))) for mode, group in neg) ==
           [('profit', 26), ('rebound', 5)] and len(set(rejected)) == 31, 'negative checks')
    return dict(stand='synthetic_engine_cycles', functions=len(names), checks=len(passes), modes=native,
                verified=results, rejections=rejected, vet=True, race=True, skipped=0,
                installed=False, executionAuthorized=False, validatedOOS=False)


def check(root):
    ensure(shutil.disk_usage(root).free > 6*2**30, 'insufficient disk reserve')
    src = stage(root)
    env = reader.build_environment(root, reader.audit.baseline.ENV)
    binary = root/'guard.test'
    reader.compile_offline(src, ['vet', '-p', '2', '-mod=readonly', '.'], env)
    reader.compile_offline(src, ['test', '-c', '-race', '-trimpath', '-ldflags=-s -w',
                                 '-p', '2', '-mod=readonly', '-o', str(binary), '.'], env)
    return suite(root, binary)


def interrupt(sig, frame):
    raise SystemExit(128+sig)


if __name__ == '__main__':
    for sig in (signal.SIGHUP, signal.SIGTERM):
        signal.signal(sig, interrupt)
    with tempfile.TemporaryDirectory(dir='/private/tmp', prefix='tt-settlement.') as tmp:
        root = Path(tmp)
        result = check(root)
    ensure(not root.exists(), 'temporary files remain')
    write(Path(sys.argv[1])/'checks.json', result)
    print('Проверок и подтестов', result['checks'], 'отклонено искажений', len(result['rejections']))
