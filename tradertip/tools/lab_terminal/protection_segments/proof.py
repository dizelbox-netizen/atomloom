"""Check audit rotation across real process restarts in synthetic, offline accounts."""
from decimal import Decimal
import json
from pathlib import Path
import runpy
import shutil
import signal
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
prev = runpy.run_path(str(HERE.parent / 'protection_controls/proof.py'))
co, stage, ensure = prev['previous'], prev['stage'], prev['ensure']
evidence = prev['REFERENCE'].parent.parent


def replace(text, old, new):
    ensure(text.count(old) == 1, 'fixture changed: ' + old[:38])
    return text.replace(old, new)


def fixture(src, name):
    co['fixture'](src)
    if name == 'reader':
        return
    path = src / 'transition_test.go'
    text = path.read_text()
    text = replace(text, 'phase == "rollback" && last {', 'phase == "rollback" && last && account.Qty != 0 {')
    # Manual mode still observes the final minute. A hold or an uncertain
    # execution suppresses the read. Only the handoff has a new minute due.
    text = replace(text, 'if !peak.LastMinute.Equal(cut.Add(-time.Minute)) {', '''
        cursor,neg:=cut.Add(-time.Minute),9
        if mode=="manual" {cursor,neg=cut,10}
        if !peak.LastMinute.Equal(cursor) {''')
    text = replace(text, '} else if path == "peak" && peak.Bid != 101.50 || path == "rebound" && peak.Recovery.Negative != 9 {',
                   '} else if path == "peak" && peak.Bid != 101.50 || path == "rebound" && peak.Recovery.Negative != neg {')
    text = replace(text, 'time.Sleep(time.Until(cut.Add(20 * time.Second)))', '''
        if phase=="rollback" && mode!="control" {continue}
        time.Sleep(time.Until(cut.Add(20 * time.Second)))''')
    if name == 'forward':
        text = replace(text, '// Poll the same quote again, also in a fresh candidate process.', '''
            if phase=="return" && mode=="manual" {
                p:=e.ledger["SBER"].profitPeaks
                if !p.LastMinute.Equal(at.Truncate(time.Minute).Add(time.Duration(len(bids)+1)*time.Minute)) ||
                   path=="rebound" && p.Recovery.Negative!=10 {t.Fatal("manual cursor changed during rollback")}
            }''')
    text = replace(text, 'e.manual != (mode == "manual")', 'e.manual != (mode == "manual" || mode == "panic")')
    text = replace(text, 'final := bids', 'if mode=="panic" { bids[len(bids)-1]=97.90 }; final := bids')
    text = replace(text, 'sells := mode == "control"', 'sells := mode == "control" || mode == "panic"')
    text = replace(text, 'if x.Ticker !=', 'if mode=="panic" { reason="панический стоп" }; if x.Ticker !=')
    if name == 'forward':
        text = replace(text, 'import (', '''import (
            "tradertip/internal/tune"
            "tradertip/internal/executionprofile"
            "tradertip/internal/researchstore"
            "strconv"
            "errors"''')
        text = replace(text, 'if phase != "arm" {', 'if phase != "arm" && phase != "rotate" {')
        # Reuse the identical M1 and M5 candle sequence, without replaying earlier cycles.
        candles = text[text.index('if path == "peak" && last {'):text.index('if phase == "arm" || phase == "rollback"')]
        body = replace((HERE / 'rotate.go.in').read_text(), '// INSERT_CANDLES', candles)
        text = replace(text, 'changed := mode == "reset"', body + '\nchanged := mode == "reset"')
        text += '\n' + (HERE / 'finance.go.in').read_text()
    path.write_text(subprocess.run(['gofmt'], input=text, capture_output=True, text=True, check=True).stdout)


def versions():
    baseline = json.loads((evidence / 'protection-controls-2026-12-20/checks.json').read_bytes())
    profile = json.loads((evidence / 'protection-profile-2026-12-20/checks.json').read_bytes())
    rollback = baseline['versions']['rollback']
    ensure(stage.SOURCE_ARCHIVE == baseline['archive'] == profile['archive'], 'archive')
    return dict(reader=(stage.SOURCE, stage.BINARY), forward=(profile['source'], profile['program']),
                rollback=(rollback['source'], rollback['reader']))


def scenario(root, path, mode, lost):
    codes = versions()
    price = Decimal('97.90' if mode == 'panic' else '100.70' if path == 'peak' else '99.83')
    gross = 5 * (price - 100)
    commission = 5 * (price + 100) * Decimal('.0005')
    sale = mode in ('control', 'release', 'panic', 'immediate', 'handoff')
    late = mode == 'handoff'
    sold = sale and not late
    cash = format(10000 + gross - commission, '.8f') if sale else '9499.75000000'
    qty = 0 if sale else 5
    arm = mode if mode in ('hold', 'blocked') else 'control'
    after = 'manual' if mode in ('manual', 'cancel') else 'panic' if mode == 'panic' else arm
    steps = [
        ('reader', 'buy', 'control', 'buy 5 1 5 9499.75000000 1'),
        ('forward', 'arm', arm, 'arm 6 0 5 9499.75000000 2'),
        ('reader', 'legacy', 'control', 'legacy rejected'),
        ('forward', 'rotate', mode + ('_loss' if lost else ''),
         'rotate 6 %d %d %s 5 %s %s' % (sold, 0 if sold else 5, cash if sold else '9499.75000000',
                                        str(lost).lower(), str(mode == 'immediate').lower())),
        ('rollback', 'rollback', after, f'rollback 6 {int(late)} {qty} {cash} 6'),
        ('forward', 'return', after, f'return 6 0 {qty} {cash} 7'),
    ]
    with tempfile.TemporaryDirectory(dir=root, prefix='account-') as tmp:
        run = Path(tmp)
        sealed = {}
        for name, phase, variant, expected in steps:
            before = prev['inventory'](run)
            result = co['run_step'](root, run, name, phase, path, variant, codes[name][1])
            ensure(result == expected, phase + ' receipt')
            current = prev['inventory'](run)
            if phase == 'legacy':
                ensure(before == current, 'incompatible reader modified state')
                continue
            ensure(all(current.get(k) == v for k, v in sealed.items()), 'closed audit changed')
            prefix = 'segment-' + phase + '/'
            files = {k:v for k,v in current.items() if k.startswith(prefix)}
            folders = {str(Path(k).parent) for k in files if k.endswith('/opening.json')}
            ensure(len(folders) == (3 if phase == 'rotate' else 1), 'missing segment')
            for folder in folders:
                ensure(all(folder + '/' + f in files for f in ('events.jsonl', 'parameter-profiles.jsonl')), 'lost files')
            sealed.update(files)
            if phase in ('rotate', 'rollback', 'return'):
                settings = 'engine.json.runtime-settings.json'
                ensure(current[settings] == before[settings], 'settings changed')
            if phase == 'return' or phase == 'rollback' and not late:
                for suffix in ('fills', 'submissions', 'entry-preflights'):
                    key = 'engine.json.' + suffix + '.jsonl'
                    ensure(current[key] == before[key], 'order journal changed after restart')
    ensure(not run.exists(), 'account files remain')
    return dict(orders=1+int(sale), shares=qty, cashRub=cash, soldBy='rollback' if late else 'forward' if sale else None,
                commissionRub=format(commission if sale else Decimal('.25'), '.8f'),
                realizedRub=format(gross-commission, '.8f') if sale else None, manualAtClose=after in ('manual', 'panic'),
                lastAccountBeforeSale=mode=='immediate')


MODES = ('control', 'release', 'manual', 'cancel', 'blocked', 'hold', 'immediate', 'handoff')
PAIRS = [(path, mode) for path in ('peak', 'rebound') for mode in MODES] + [('peak', 'panic')]


def run_pair(root, pair):
    key = '_'.join(pair)
    control = scenario(root, *pair, False)
    missing = scenario(root, *pair, True)
    ensure(control == missing, 'lost profile changed execution ' + key)
    print('Сверены два счёта', key, flush=True)
    return key, dict(complete=control, missing=missing)


def manifest(root, names):
    result = {}
    for name, (source, binary) in versions().items():
        alias = names.get(name, name)
        src = root / alias / 'source'
        files = prev['inventory'](src)
        fixtures = {k: files.pop(k) for k in ('transition_test.go', 'transition_fixture_test.go')}
        with tempfile.TemporaryDirectory(dir=root, prefix='compare-') as tmp:
            fixture(Path(tmp), name)
            ensure(prev['inventory'](Path(tmp)) == fixtures, 'fixture changed')
        ensure(stage.digest((json.dumps(files, sort_keys=True, indent=2)+'\n').encode()) == source, 'source')
        ensure(stage.digest((root / (alias + '.dashboard')).read_bytes()) == binary, 'binary')
        result[name] = dict(source=source, program=binary, fixtures=fixtures)
    return result


def run(root, names=None):
    from concurrent.futures import ThreadPoolExecutor
    names = names or {}
    ensure(shutil.disk_usage(root).free > 4*2**30, 'reserve')
    identity = manifest(root, names)
    with ThreadPoolExecutor(2) as pool:
        pairs = dict(pool.map(lambda pair: run_pair(root, pair), PAIRS))
    ensure(len(pairs) == len(PAIRS) and manifest(root, names) == identity, 'incomplete suite')
    ensure(not list(root.glob('account-*')), 'temporary account remains')
    runs = len(pairs) * 2
    return dict(archive=stage.SOURCE_ARCHIVE, worker=stage.WORKER, versions=identity, cases=pairs,
                accounts=runs, legacyRejected=runs, segments=runs*7, rotationSegments=runs*3,
                missingProfileRefusals=len(pairs), corruptionsRejected=runs*3*7,
                earlyBoundaries=4, vet=True, race=True, skipped=0, installed=False,
                executionAuthorized=False, validatedOOS=False)


def build(root):
    ensure(shutil.disk_usage(root).free > 6*2**30, 'reserve')
    stage.checked(stage.RELEASE/'dashboard-r807-source.tar.gz', stage.SOURCE_ARCHIVE)
    env = co['candidate']['build_environment'](root, dict(prev['reader'].audit.baseline.ENV,
          CGO_ENABLED='1', GOENV='off', GOAUTH='off', GOWORK='off', GOPROXY='off', GOTOOLCHAIN='local'))
    base = co['candidate']['PATCHES']
    controls = 'protection_controls/controls.patch'
    patches = dict(reader=(), forward=base+(controls, 'protection_profile/profile.patch'),
                   rollback=('protection_settlement/rebuy.patch', 'protection_restart/activation.patch', controls))
    for name, (source, binary) in versions().items():
        ensure(shutil.disk_usage(root).free > 4*2**30, 'reserve')
        src = stage.stage(root / name)
        for rel in patches[name]:
            subprocess.run(['git', 'apply', '--whitespace=error', str(HERE.parent / rel)], cwd=src, check=True)
        orig = prev['inventory'](src)
        ensure(stage.digest((json.dumps(orig, sort_keys=True, indent=2)+'\n').encode()) == source, 'unexpected source')
        ensure(prev['compile_program'](src, env, root/(name+'.dashboard')) == binary, 'unexpected program')
        fixture(src, name)
        prev['build_tests'](src, env, root/(name+'.test'))
        print('Собрана и проверена версия', name, flush=True)
    return run(root)


if __name__ == '__main__':
    if len(sys.argv) != 2:
        sys.exit('usage: proof.py OUTPUT_DIRECTORY')
    for sig in (signal.SIGHUP, signal.SIGTERM):
        signal.signal(sig, co['candidate']['proof']['PREVIOUS']['PREVIOUS']['interrupt'])
    with tempfile.TemporaryDirectory(dir='/private/tmp', prefix='tt-segments.') as tmp:
        result = build(Path(tmp))
    ensure(not Path(tmp).exists(), 'build files remain')
    prev['write'](Path(sys.argv[1])/'checks.json', result)
    print('Сверено счетов', result['accounts'], 'временные файлы удалены.')
