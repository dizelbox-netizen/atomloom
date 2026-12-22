"""Replay the 15 active expressions on their original 162-session calendars."""
import argparse
from collections import Counter, defaultdict
from contextlib import closing
import csv
from decimal import Decimal as D
import gzip
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

sys.path.insert(0,str(Path(__file__).resolve().parents[4]))
from tools.lab_queue.compact_receipts.window_guard.replay import (
    DATA, DEST, ROOT, REGISTRY, BINARY, LIMITS, SANDBOX, tests, signature, readonly,
    save_once, ensure, wire, sha)
from tools.lab_queue.compact_receipts.extended.portfolio import (
    income, CHECK, PROFIT, SIDES, coverage, verify_arm, dump, summarize, REGISTRY as FORMULAS)

FOLDER=DEST/'follow'
FILES=('scenarios.csv','portfolios.csv','results.json','proofs.json')


def jobs():
    sample=DEST/'verified/windows.csv'
    ensure(sha(sample.read_bytes())=='d646725fa601532945c647d70e2a7c382110094511707c97cf94157f9c7a1826'
           and sha((FOLDER/'PROTOCOL.md').read_bytes())=='8fb250ffb6a9e9dcdafc1d87ab920a7c77a31a85db61d9d7b99ecd4b7964e130',
           'Changed protocol or cohort')
    with sample.open() as f:
        records={r['number']:r for r in csv.DictReader(f) if r['activityDate']}
    with (DATA/'delta/stops.csv').open(encoding='utf-8-sig') as f:
        stops={r['number']:r for r in csv.DictReader(f)}
    items={}
    with closing(readonly(REGISTRY)) as db:
        db.execute('PRAGMA query_only=ON')
        for n, plans in tests().items():
            if 'active' not in plans:
                continue
            item=records[n]
            ensure(item['samePrior']==item['sameActivity']==item['finalComplete']=='True','Failed control')
            doc,pin,raw=db.execute("""SELECT s.document,s.sha256,f.receipt FROM factory_minute_screen f
                JOIN trial t ON t.id=f.trial JOIN specification s ON s.id=t.specification
                WHERE f.rowid=?""",(stops[n]['rowid'],)).fetchone()
            ensure(sha(doc)==pin and sha(raw)==stops[n]['receipt'],'Original evidence changed')
            spec=json.loads(doc)
            before=json.loads(raw,parse_float=D)
            job=plans.get('repaired',plans['incident'])
            request=job['Request']
            days=spec['policy']['days']
            idx=days.index(item['incident'])
            sessions=spec['inventory']
            ensure((len(days),days[0],days[-1])==(162,'2026-06-12','2026-12-02')
                   and request['Policy']==spec['policy']['execution']
                   and [d['day'] for d in sessions]==spec['policy']['warmupDays']+days
                   and [d['day'] for d in before['days']]==days
                   and sessions[idx:idx+request['warmupSessions']+1]==request['Days']
                   and len(spec['policy']['warmupDays'])==request['warmupSessions']
                   and before['strategyVersionSHA256']==item['original'] and before['protocolSHA256']==pin
                   and job['Cases']==plans['repeated']['Cases'],'Unexpected scope')
            request['Days']=sessions
            items[n]=(job,item['version'],before,idx)
    ensure(len(items)==15 and items.keys()==records.keys(),'Not all active formulas found')
    return items


def check(path, n, task, totals, tape):
    job,version,old,index=task
    obj=json.loads(gzip.decompress(path.read_bytes()))
    data=obj['output'].encode()
    ensure(obj['input']==signature(job) and obj['digest']==sha(data) and
           json.loads(data)['registry']==FORMULAS,'Job mismatch')
    (record,digest),=CHECK['saved'](data)
    r=record['Result']
    q=job['Request']
    sessions=q['Days'][q['warmupSessions']:]
    inventory={x['day']:x['candles'] for x in sessions}
    ensure(record['Name']==n and r['strategyVersionSHA256']==version and
           r['symbols']==old['symbols'] and len(r['symbols'])==15 and r['capitalRub']==1000000 and
           [d['day'] for d in r['days']]==list(inventory) and len(inventory)==162
           and not r['executionAuthorized'] and not r['validatedOOS'],'Wrong trial')
    changes=[x['day'] for x,y in zip(r['days'][:index],old['days'][:index],strict=True) if x!=y]
    income(r,q)
    for f in record['Fills'] or []:
        day=f['SourceMinute'][:10]
        ensure(f['Scenario'] in PROFIT and f['Arm'] in SIDES and day in inventory and
               f['DataSHA256']==inventory[day][f['Ticker']],'Source file changed')
    totals['fills']+=len(record['Fills'] or ())
    gap=coverage(r)
    scenarios=[]
    for scenario in PROFIT:
        for side in SIDES:
            score=verify_arm(record,scenario,side,totals,tape)
            scenarios.append(dict(number=n,scenario=scenario,side=side,**score))
    book=dict(number=n,capital=r['capitalRub'],days=len(inventory),complete=all(s['complete'] for s in scenarios),
              incompleteEntryDays=gap,priorDays=index,changedDays=len(changes))
    for label,score in zip(('base','stress'),(scenarios[0],scenarios[2]),strict=True):
        for field,k in [('net','netRub'),('closed','closes'),('open','remaining'),('first','firstRub'),
                        ('second','secondRub'),('exFive','withoutFiveRub')]:
            book[label+'_'+field]=score[k]
    proof=dict(number=n,source=old['strategyVersionSHA256'],version=version,changed=changes,request=obj['input'],
               receipt=digest,output=obj['digest'],withFills=record['SHA'])
    return scenarios,book,proof


def verify(src,out,queue,partial):
    totals,tape=Counter(),defaultdict(dict)
    rows,books,proofs,pending=[],[],[],[]
    for n,task in queue.items():
        path=src/(n+'.json.gz')
        if partial and not path.exists():
            pending.append(n)
            continue
        scenarios,book,proof=check(path,n,task,totals,tape)
        rows.extend(scenarios)
        books.append(book)
        proofs.append(proof)
    ensure(books and totals['fills']==totals['formulaFills']+totals['unconditionalFills'],'Unchecked fills')
    for (day,ticker,pin),obs in sorted(tape.items()):
        source=CHECK['observations'](CHECK['RAW'],day,ticker,pin)
        for at,candle in obs.items():
            ensure((source[at].opening,source[at].volume)==candle,'Minute price or volume mismatch')
    totals.update(sourceDays=len(tape),sourceMinutes=sum(map(len,tape.values())))
    for book in books:
        book['passed']=False
    same=[b for b in books if b['changedDays']==0]
    result=dict(target=len(queue),checked=len(books),pending=pending,checks=totals,
                changed=[b['number'] for b in books if b['changedDays']],filters=summarize(same),
                executionAuthorized=False,validatedOOS=False)
    out.mkdir(mode=0o700,exist_ok=False)
    CHECK['write'](out,'scenarios.csv',rows)
    CHECK['write'](out,'portfolios.csv',books)
    dump(out/'results.json',result)
    dump(out/'proofs.json',proofs)
    print(wire(result).decode(),flush=True)
    return [b['number'] for b in books]


def run(work,queue):
    binary=work/'original/replay'
    store=work/'guard-history'
    ensure(not work.is_relative_to(ROOT) and not work.stat().st_mode & 0o077 and
           binary.resolve()==binary and store.resolve()==store and sha(binary.read_bytes())==BINARY,
           'Verified private build required')
    store.mkdir(mode=0o700,exist_ok=True)
    archive=FOLDER/'receipts'
    archive.mkdir(mode=0o700,exist_ok=True)
    for idx,(n,task) in enumerate(queue.items(),1):
        job=task[0]
        path=store/(n+'.json.gz')
        saved=archive/path.name
        if saved.exists() and not path.exists():
            save_once(path,saved.read_bytes())
        if not path.exists():
            ensure(sha(binary.read_bytes())==BINARY and shutil.disk_usage(work).free>6<<30,
                   'Calculator or disk changed')
            print('Start',n,flush=True)
            proc=subprocess.run([*SANDBOX,str(binary)],input=wire(job),env=LIMITS,
                                capture_output=True,timeout=2700)
            ensure(proc.returncode==0,proc.stderr[:150].decode(errors='replace'))
            obj=dict(input=signature(job),output=proc.stdout.decode(),digest=sha(proc.stdout))
            save_once(path,gzip.compress(wire(obj),mtime=0))
        if saved.exists() and (FOLDER/('checkpoint-%02d'%idx)/'SHA256SUMS').exists() and idx<len(queue):
            ensure(path.read_bytes()==saved.read_bytes(),'Changed saved receipt')
            continue
        with tempfile.TemporaryDirectory(dir=store) as folder:
            temp=Path(folder)/'verified'
            ready=verify(store,temp,queue,True)
            point=FOLDER/('checkpoint-%02d'%len(ready))
            point.mkdir(mode=0o700,exist_ok=True)
            for key in ready:
                name=key+'.json.gz'
                save_once(archive/name,(store/name).read_bytes())
            for name in FILES:
                save_once(point/name,(temp/name).read_bytes())
            paths=[point/f for f in FILES]+[archive/(num+'.json.gz') for num in ready]
            save_once(point/'SHA256SUMS',''.join(sha(p.read_bytes())+'  '+str(p.relative_to(FOLDER))+'\n'
                                                  for p in paths).encode())


if __name__=='__main__':
    ensure(__debug__,'Enable verification')
    os.umask(0o077)
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument('command',choices=('run','check'))
    parser.add_argument('source',type=Path)
    parser.add_argument('dest',type=Path,nargs='?')
    parser.add_argument('--partial',action='store_true')
    args=parser.parse_args()
    if args.command=='run':
        run(args.source.resolve(),jobs())
    else:
        ensure(args.dest is not None,'Output directory required')
        verify(args.source,args.dest,jobs(),args.partial)
