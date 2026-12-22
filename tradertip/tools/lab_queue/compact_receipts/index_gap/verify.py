"""Verify paired offline replays. Incomplete trials never contribute an eligible return."""
from collections import Counter, defaultdict
import csv
from decimal import Decimal as D
import gzip
import json
from pathlib import Path
import runpy
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[4]))
from tools.lab_queue.compact_receipts.index_gap.replay import DATA, GAP, inputs, sha, wire, ensure
from tools.lab_queue.compact_receipts.portfolio_screen import coverage
from tools.lab_queue.compact_receipts.screen import PROFIT, dump, arm

CHECK = runpy.run_path(str(DATA.parent/'vol-complete-2026-12-18/check.py'))
SIDES = ('formula', 'unconditional')
FIRST = '2026-07-13'
REGISTRY = '88e1dac7485cf27796c968b5538ec68ed68541b28fc9a200f4b8b9af44218521'


def load(src, name, job, label):
    folder = src/label/'results'
    pack = (folder/(name+'.json.gz')).read_bytes()
    data = gzip.decompress(pack)
    pins = (folder/(name+'.pins')).read_bytes()
    binary = src/label/'replay'
    digest = sha(binary.read_bytes()) if binary.exists() else (src/label/'binary.sha256').read_text().strip()
    ensure(pins == wire([sha(wire([digest,job])),sha(data)]), 'Unmatched input or calculator')
    ensure(json.loads(data)['registry']==REGISTRY,'Calculator registry')
    (row, result_hash), = CHECK['saved'](data)
    ensure(row['Name']==name and row['Result']['executionAuthorized'] is False
           and row['Result']['validatedOOS'] is False, 'Unexpected scope')
    return row, dict(binary=digest,output=sha(data),receipt=result_hash,withFills=row['SHA'])


def complete_length(days, scenario, side):
    for n,day in enumerate(days):
        state = day['scenarios'][scenario][side]
        if (state['state'] not in ('COMPLETE','OPEN_POSITION') or state.get('netRub') is None
                or state.get('residualShares') and state.get('markedNetRub') is None):
            return n
    return len(days)


def verify_arm(row, scenario, side, checks, tapes):
    r = row['Result']
    days = r['days']
    n = complete_length(days,scenario,side)
    ensure(n>0,'Empty trial')
    total = r['totals'][scenario][side]
    ensure(total.get('completeSessions',0)+total.get('markedSessions',0)==n, 'Unexpected resumption')
    section = dict(row,Result=dict(r,days=days[:n]))
    score = CHECK['arm'](section,scenario,side,checks,tapes,(n,days[0]['day'],days[n-1]['day']))
    if n==len(days) and side=='formula':
        other=arm(r,scenario)
        ensure(other is not None and all(score[a]==other[b] for a,b in (
            ('netRub','net'),('closes','closed'),('remaining','open'),('firstRub','first'),
            ('secondRub','second'),('withoutFiveRub','exFive'),('passScreen','eligible'))), 'Different screen')
    score.update(sessions=n,complete=n==len(days),stop='' if n==len(days) else days[n]['day'],
                 reason='' if n==len(days) else days[n]['scenarios'][scenario][side].get('reason',''))
    score['passScreen'] = score['passScreen'] and score['complete']
    return score


def check_pair(src,name,job,receipt,checks,tapes):
    before, proof_a = load(src,name,job,'original')
    after, proof_b = load(src,name,job,'candidate')
    a,b = before['Result'],after['Result']
    recorded = {k:v for k,v in receipt.items() if k not in ('ideaID','trialID','protocolSHA256')}
    ensure(json.loads(wire(recorded),parse_float=D)==a, 'Baseline differs from registry')
    ensure(all(a[k]==b[k] for k in ('schema','inputSHA256','symbols','capitalRub','strategyVersionSHA256')),
           'Changed inputs')
    days = [x['day'] for x in a['days']]
    ensure([x['day'] for x in b['days']]==days and (len(days),days[0],days[-1])==(139,'2026-06-15','2026-12-02')
           and b['capitalRub']==1000000 and len(b['symbols'])==15, 'Wrong calendar or exposure')
    n = days.index(FIRST)
    ensure(n==20 and days[n-1]=='2026-07-10' and a['days'][:n]==b['days'][:n], 'Changed earlier sessions')
    prefix = before['Fills'] or []
    fills = after['Fills'] or []
    ensure(prefix==[f for f in fills if f['SourceMinute'][:10]<FIRST], 'Changed earlier fills')
    inventory = {d['day']:d['candles'] for d in job['Request']['Days']}
    for f in fills:
        day = f['SourceMinute'][:10]
        ensure(day in days and f['Scenario'] in PROFIT and f['Arm'] in SIDES and
               f['DataSHA256']==inventory[day][f['Ticker']], 'Unexpected execution')
    for scenario in PROFIT:
        for side in SIDES:
            ensure(a['days'][n]['scenarios'][scenario][side].get('reason')==GAP, 'Different stop')
            first = b['days'][n]['scenarios'][scenario][side]
            ensure(first.get('reason')!=GAP and D(first.get('dividendNetRub',0))==0, 'Gap or false distribution')
    skipped = coverage(b)
    rows = []
    for scenario in PROFIT:
        for side in SIDES:
            score = verify_arm(after,scenario,side,checks,tapes)
            rows.append(dict(number=name,scenario=scenario,side=side,skipped=skipped,**score))
    passed = (not skipped and all(x['complete'] for x in rows) and
              all(x['passScreen'] for x in rows if x['side']=='formula') and
              rows[0]['netRub']*100 > 8*b['capitalRub'])
    checks['prefixFills'] += len(prefix)
    checks['allFills'] += len(fills)
    checks['prefixDays'] += n
    return rows,dict(number=name,version=b['strategyVersionSHA256'],input=b['inputSHA256'],
                     protocol=receipt['protocolSHA256'],original=proof_a,candidate=proof_b,
                     complete=all(x['complete'] for x in rows),skipped=skipped,passed=passed)


def verify(src,out,partial=False):
    ensure(__debug__, 'Run without optimization')
    jobs = inputs()
    checks = Counter()
    tapes = defaultdict(dict)
    outcomes,proofs,pending = [],[],[]
    for name,(job,receipt) in jobs.items():
        if partial and not all((src/k/'results'/(name+'.pins')).is_file() for k in ('original','candidate')):
            pending.append(name)
            continue
        rows,proof = check_pair(src,name,job,receipt,checks,tapes)
        outcomes.extend(rows)
        proofs.append(proof)
    ensure(proofs and checks['allFills']==checks['formulaFills']+checks['unconditionalFills'], 'Missing fills')
    for (day,symbol,pin),samples in sorted(tapes.items()):
        source = CHECK['observations'](CHECK['RAW'],day,symbol,pin)
        for ix,price_volume in samples.items():
            ensure((source[ix].opening,source[ix].volume)==price_volume,'Source minute')
    checks.update(sourceDays=len(tapes),sourceMinutes=sum(map(len,tapes.values())))
    result = dict(target=len(jobs),checked=len(proofs),pending=pending,checks=checks,
                  complete=sum(p['complete'] for p in proofs),
                  fullCoverage=sum(p['complete'] and not p['skipped'] for p in proofs),
                  advanced=[p['number'] for p in proofs if p['passed']],
                  executionAuthorized=False,validatedOOS=False)
    out.mkdir(exist_ok=False,parents=True)
    with (out/'scenarios.csv').open('x',newline='') as f:
        w=csv.DictWriter(f,fieldnames=list(outcomes[0]),lineterminator='\n')
        w.writeheader()
        w.writerows(outcomes)
    dump(out/'proofs.json',proofs)
    dump(out/'results.json',result)
    print(wire(result).decode())


if __name__=='__main__':
    verify(Path(sys.argv[1]),Path(sys.argv[2]),'--partial' in sys.argv[3:])
