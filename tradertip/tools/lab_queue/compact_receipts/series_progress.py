"""Count each portfolio number once across the two December 20 studies."""
import argparse
import csv
from decimal import Decimal
import json
from pathlib import Path
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[3]))
from tools.lab_queue.compact_receipts.portfolio_screen import ensure, flags, sha, summarize

ROOT = Path(__file__).resolve().parents[3]
EVIDENCE = ROOT/'docs/ui-audit/evidence'
MAIN = EVIDENCE/'rv5-extended-2026-12-20'
GUARDS = EVIDENCE/'constant-guards-2026-12-20'


def read(path):
    pins = {}
    for line in (path/'SHA256SUMS').read_text().splitlines():
        digest, filename = line.split('  ', 1)
        pins[filename] = digest
    for name in ('portfolios.csv', 'scenarios.csv', 'proofs.json', 'results.json'):
        file = path/name
        digest = pins.get(str(file.relative_to(ROOT)), pins.get(str(file.relative_to(path.parent))))
        ensure(digest == sha(file.read_bytes()), 'checksum mismatch '+str(file))
    result = json.loads((path/'results.json').read_bytes())
    ensure(result['executionAuthorized'] is result['validatedOOS'] is False, 'unexpected approval')
    rows = list(csv.DictReader((path/'portfolios.csv').read_text().splitlines()))
    for r in rows:
        ensure(r['complete'] in ('True','False') and r['number'].isdecimal(), 'invalid row')
        r['complete'] = r['complete']=='True'
        for key in ('days','base_open','stress_open','incompleteEntryDays','base_closed','stress_closed'):
            r[key] = int(r[key])
        ensure(r['days'] in (162,328) and Decimal(r['capital'])==1000000, 'different study')
    unchanged = [r for r in rows if not int(r.get('changedDays',0))]
    ensure(summarize(unchanged)==result['filters'], 'screen changed')
    return rows, result


def progress(main, guards, corrections):
    groups = [(MAIN,4,4), (MAIN/'remaining',main,46),
              (GUARDS/'follow',15,15), (GUARDS/'inactive',guards,49)]
    seen, done, ids, waiting = set(), {}, {}, {}
    for directory, count, total in groups:
        path = directory/f'checkpoint-{count:02d}'
        rows, result = read(path)
        numbers = [r['number'] for r in rows]
        pending = result['pending']
        cohort = set(numbers+pending)
        ensure(result['target']==total==len(cohort)==len(numbers)+len(pending)
               and len(rows)==result['checked']==count and not seen & cohort, 'duplicate or missing number')
        seen.update(cohort)
        done.update(zip(numbers,rows,strict=True))
        ids[directory] = numbers
        waiting[directory.name] = pending
    ensure(len(seen)==114, 'unexpected group size')
    for number in corrections:
        ensure(number in ids[MAIN/'remaining'] and not done[number]['complete'], 'unexpected retry')
        (row,), _ = read(GUARDS/'extended'/number)
        ensure(row['number']==number and row['complete'] and row['sameFormulaFills']=='True'
               and not int(row['changedDays']) and int(row['priorDays'])>0, 'nonmatching retry')
        done[number] = row

    def stats(keys):
        sample = [done[k] for k in keys]
        changed = [r['number'] for r in sample if int(r.get('changedDays',0))]
        comparable = [r for r in sample if r['number'] not in changed and r['complete']]
        positive = [r for r in comparable if flags(r)['positive']]
        return dict(checked=len(sample), changed=changed, incomplete=[r['number'] for r in sample if not r['complete']],
                    positiveBoth=[dict(number=r['number'], base=r['base_net'], stress=r['stress_net'],
                                       closes=[r['base_closed'],r['stress_closed']],
                                       failed=[k for k,v in flags(r).items() if not v]) for r in positive],
                    screen=summarize(comparable))
    return dict(rv5=stats(ids[MAIN]+ids[MAIN/'remaining']),
                guards=stats(ids[GUARDS/'follow']+ids[GUARDS/'inactive']), total=stats(done),
                pending=waiting['remaining']+waiting['inactive'], retries=corrections,
                executionAuthorized=False, validatedOOS=False)


if __name__=='__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('main',type=int,choices=range(1,47))
    parser.add_argument('guards',type=int,choices=range(1,50))
    parser.add_argument('corrections',nargs='*')
    args = parser.parse_args()
    print(json.dumps(progress(args.main,args.guards,args.corrections), indent=2, ensure_ascii=False))
