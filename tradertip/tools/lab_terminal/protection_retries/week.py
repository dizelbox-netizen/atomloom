"""Replay the week separately from the longer historical experiment."""
from pathlib import Path
from decimal import Decimal as D
from hashlib import sha256
import csv
import gzip
import io
import json
import runpy
import sys

HERE = Path(__file__).resolve().parent
a = runpy.run_path(str(HERE.parent/'protection_decline/analyze.py'))
op, at, ensure, source = (a[k] for k in ('op','at','ensure','DOC'))
dest = source.parent/'protection-retries-2026-12-21'
protocol = 'c2dc4c89882a2f8e5c817b0ba512da4a285bbc764ed905c372f341bb6cc77b52'


def run():
    ensure(__debug__ and sha256((dest/'WEEK.md').read_bytes()).hexdigest()==protocol,'week protocol')
    record = json.loads(gzip.decompress((source/'trace.json.gz').read_bytes()))
    prior, _ = a['analyze'](record)
    reference = {(r['index'],r['method'],r['delay'],r['retry']):r for r in prior
                 if r['rule']=='Current' and r['scope']=='full'}
    ensure(len(reference)==160,'weekly reference')
    trades, bars, clocks = a['inputs']()
    fills = op.read(source.parent/'protection-fills-2026-12-20/fills.json')['rows']
    stream = iter(record['points'])
    rows = []
    for method, scope, index, indices, _ in a['frames']():
        points = {i:next(stream) for i in indices}
        if scope!='full':
            continue
        t, seq = trades[index-1], bars[index-1]
        tape = op.tape(t,seq)
        cutoff = at(fills[index-1]['sale']['candidate'])
        prices = op.evaluate(t,seq,tape,method=='bid',clocks[index-1])[2]
        first = next((i for i,p in points.items() if p['Current'] and at(seq[i][0])<cutoff),None)
        # The time series has already been observed by the Go engine.
        # Suppress only dispatch, retaining the observation in all later decisions.
        skipped = dict(points)
        if first is not None:
            skipped[first] = dict(points[first],Current='')
        for lag in op.DELAYS:
            data = dict(index=index, ticker=t['ticker'], day=at(t['opened']).date().isoformat(),
                        method=method, delay=lag, actual=D(t['net']))
            for mode in ('all','firstOnly','missFirst'):
                mask = skipped if mode=='missFirst' else points
                again = mode!='firstOnly'
                run = a['run_one'](t,seq,tape,cutoff,prices,mask,method,'Current',lag,again)
                if mask is points:
                    old = reference[index,method,lag,again]
                    ensure(all(old[k]==v for k,v in run.items()),'weekly result')
                else:
                    ensure(run['signals']==data['allSignals']-int(first is not None) and
                           (not run['attempts'] or first<run['trials'][0]['i']), 'skipped dispatch')
                final = run['trials'][-1] if run['filled'] else {}
                data.update({mode+k.capitalize():run[k] for k in ('signals','attempts','first','filled','net')})
                data[mode+'FirstState'] = run['firstState']
                data[mode+'FilledSignal'] = final.get('time','')
                data[mode+'Executed'] = run['executed']
            data['withRetriesRub'] = data['allNet']-data['firstOnlyNet']
            data['withFirstRub'] = data['allNet']-data['missFirstNet']
            rows.append(data)
    ensure(next(stream,None) is None and len(rows)==80,'missing data')
    for method in a['METHODS']:
        for lag in op.DELAYS:
            part = [r for r in rows if r['method']==method and r['delay']==lag]
            ensure(len(part)==20 and sum(r['actual'] for r in part)==D('-3087.036175'),'cash')
            print(method,lag,*(f"{k} {sum(r[k] for r in part)}" for k in
                  ('firstOnlyNet','allNet','missFirstNet','allAttempts','missFirstAttempts')))
    buffer = io.StringIO()
    w = csv.DictWriter(buffer,fieldnames=list(rows[0]),lineterminator='\n')
    w.writeheader()
    w.writerows(rows)
    return buffer.getvalue().encode()


if __name__=='__main__':
    target = dest/'week.csv'
    result = run()
    if sys.argv[1:]==['--save']:
        with target.open('xb') as out:
            out.write(result)
    else:
        ensure(not sys.argv[1:] and target.read_bytes()==result,'weekly table')
