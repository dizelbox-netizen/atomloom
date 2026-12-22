"""Deliver an identical commission correction after two process restarts, only to isolated test ledgers."""
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
import json
import re
import shutil
import sys
import tempfile

sys.path.insert(0, str(Path(__file__).resolve().parent))
from study import DOC, PARENT, combined, late, old, ensure


def compile_test(base, target):
    # Use the same engine as the M1 test. Extend only the fixture and keep
    # the original test executable for generating and checking each sale.
    parts = combined.parts
    def extra(src, unused):
        combined.edit(src / 'combined_test.go', [
            ('if phase == "apply" && view.correction {', '''if view.correction {
                if phase == "restart" {
                    time.Sleep(time.Duration(len(bytes.Split(lateBytes(t, ledger.statePath+".fee-observations.jsonl"), []byte{'\\n'})))*time.Second)
                }'''),
            ('!correct || count != 1 || row["allocation"]', '!correct || count > 3 || row["allocation"]'),
            ('count != 2 && correct', '(count < 2 || count > 4) && correct')])
        original[-1](src, target)
    original = (old.tests, late.extra, late.compile_tests, parts.original_compile, combined.compile_tests)
    try:
        old.tests, late.extra = late.fixtures, combined.extra
        late.compile_tests, parts.original_compile = parts.fixtures, combined.fixtures
        combined.compile_tests = extra
        old.integration(base)
    finally:
        old.tests, late.extra, late.compile_tests, parts.original_compile, combined.compile_tests = original


def account(base, pin, binary, key):
    path, flag, revision = key.split('_')
    mode = 'lost_restart_' + flag + '_' + revision
    with tempfile.TemporaryDirectory(dir=base, prefix='redelivery-') as folder:
        src = Path(folder)/'original'
        src.mkdir()
        for phase in ('buy', 'arm', 'send'):
            out = combined.invoke(base, pin, src, phase, path, mode)
            posts = re.findall(r'(?m)^dispatch (.+)$', out)
            ensure(posts == (['1 2 1 0'] if phase == 'send' else []), 'sale count')
        original = combined.inventory(src)
        ledger = Path(folder)/'copy'
        shutil.copytree(src, ledger)
        out = combined.invoke(base, pin, ledger, 'apply', path, mode)
        ensure('combined-books apply 2' in out, 'initial correction')
        fee = 'original_view/engine.json.fee-observations.jsonl'
        before = combined.inventory(ledger)
        stable = {k: v for k, v in before.items() if k.startswith(('original_view/', 'adjusted_view/'))
                  and (k.endswith(('.fills.jsonl', '.submissions.jsonl', '.fee-observations.jsonl')) or
                       '/trades/' in k and k.endswith('.json')) and k != fee}
        ensure(len(stable) == 7, 'ledger files')
        record = (ledger/fee).read_bytes()
        initial = json.loads(record.splitlines()[-1])
        ensure(initial['new_shares'] == 0 and initial['allocation'] == 'cumulative_only_requires_reconciliation',
               'first observation')
        for _ in range(2):
            out, _ = old.prior['invoke'](binary, ledger, pin, ['TestCombinedSale'], 'restart', path, mode)
            ensure('combined-books restart 2' in out and 'dispatch ' not in out, 'unexpected action')
            now = combined.inventory(ledger)
            ensure(all(now.get(k) == v for k, v in stable.items()) and set(now) == set(before), 'ledger changed')
            after = (ledger/fee).read_bytes()
            tail = after[len(record):]
            ensure(after.startswith(record) and tail.endswith(b'\n') and tail.count(b'\n') == 1, 'receipt count')
            item = json.loads(tail)
            ensure(item['observed_at'] != initial['observed_at'] and
                   dict(item, observed_at=initial['observed_at']) == initial, 'different revision')
            record = after
        ensure(combined.inventory(src) == original, 'original changed')
    print('Повтор комиссии после двух перезапусков', key, flush=True)
    return key


def run():
    base = old.check()
    pins = late.pins(base)
    reference = json.loads((DOC/'checks.json').read_bytes())
    ensure(pins['program'] == reference['program'] and pins['source'] == reference['source'], 'reference')
    with tempfile.TemporaryDirectory(dir=base) as tmp:
        binary = Path(tmp)/'redelivery.test'
        compile_test(base, binary)
        ensure(late.pins(base) == pins, 'replaced reference tests')
        with ThreadPoolExecutor(2) as pool:
            keys = list(pool.map(lambda k: account(base, pins['program'], binary, k), sorted(PARENT['accounts'])))
    ensure(len(keys) == 8 and not binary.exists(), 'scope')
    return dict(program=pins['program'], accounts=keys, perAccount=dict(restarts=2, posts=1,
                correctionReads=6, correctionObservations=3, distinctCorrections=1, repeatedFills=0,
                chargesAfterRestart=0, newOrdersAfterRestart=0), network=False, installed=False)


if __name__ == '__main__':
    ensure(sys.argv[1:] in ([], ['--save']), 'usage')
    raw = (json.dumps(run(), sort_keys=True, indent=2)+'\n').encode()
    dest = DOC/'redelivery.json'
    if sys.argv[1:]:
        with dest.open('xb') as out:
            out.write(raw)
    else:
        ensure(raw == dest.read_bytes(), 'changed results')
