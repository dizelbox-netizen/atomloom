"""Complete the 49 archived histories with no observed entries before the first error."""
from collections import Counter,defaultdict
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
from tools.lab_queue.compact_receipts.window_guard import history as h
from tools.lab_queue.compact_receipts.extended.portfolio import save_once

FOLDER = h.DEST/'inactive'
PIN = '7e952b35048c29f661639d6c26deedce9577a889f5d1f96e6b8550967deeeba6'


def cohort():
    sample = h.DEST/'verified/windows.csv'
    h.ensure(h.sha(sample.read_bytes())=='d646725fa601532945c647d70e2a7c382110094511707c97cf94157f9c7a1826'
             and h.sha((FOLDER/'PROTOCOL.md').read_bytes())==PIN,'Changed protocol')
    with sample.open() as f:
        records = {r['number']:r for r in csv.DictReader(f) if not r['activityDate']}
    with (h.DATA/'delta/stops.csv').open(encoding='utf-8-sig') as f:
        stops = {r['number']:r for r in csv.DictReader(f)}
    queue = {}
    with closing(h.readonly(h.REGISTRY)) as db:
        db.execute('PRAGMA query_only=ON')
        for n, cases in h.tests().items():
            if 'active' in cases:
                continue
            info = records[n]
            doc,pin,raw = db.execute("""SELECT s.document,s.sha256,f.receipt FROM factory_minute_screen f
                JOIN trial t ON t.id=f.trial JOIN specification s ON s.id=t.specification
                WHERE f.rowid=?""",(stops[n]['rowid'],)).fetchone()
            h.ensure(h.sha(doc)==pin and h.sha(raw)==stops[n]['receipt'],'Original evidence changed')
            spec = json.loads(doc)
            original = json.loads(raw,parse_float=D)
            job = cases.get('repaired',cases['incident'])
            q = job['Request']
            plan = spec['policy']
            days = plan['days']
            idx = days.index(info['incident'])
            sessions = spec['inventory']
            h.ensure(info['samePrior']==info['finalComplete']=='True' and
                     original['strategyVersionSHA256']==info['original'] and original['protocolSHA256']==pin
                     and q['Policy']==plan['execution'] and q['warmupSessions']==len(plan['warmupDays'])
                     and [d['day'] for d in sessions]==plan['warmupDays']+days
                     and [d['day'] for d in original['days']]==days and days[-1]=='2026-12-02'
                     and sessions[idx:idx+q['warmupSessions']+1]==q['Days']
                     and not any(s['formula']['entries'] for day in original['days'][:idx]
                                 for s in day['scenarios'].values()), 'Changed scope')
            h.ensure((len(days),days[0])==((162,'2026-06-12') if int(n)<9000 else (328,'2025-12-12')),
                     'Wrong calendar')
            q['Days'] = sessions
            queue[n] = job,info['version'],original,idx
    h.ensure(queue.keys()==records.keys() and Counter(x[3] for x in queue.values())=={35:13,69:16,70:20},
             'Missing members')
    return dict(sorted(queue.items(),key=lambda x:int(x[0])))


def audit(path,n,task,totals,tape):
    if len(task[2]['days'])==162:
        return h.check(path,n,task,totals,tape)
    job,version,old,index = task
    obj = json.loads(gzip.decompress(path.read_bytes()))
    data = obj['output'].encode()
    h.ensure(obj['input']==h.signature(job) and obj['digest']==h.sha(data) and
             json.loads(data)['registry']==h.FORMULAS,'Invalid receipt')
    (record,digest), = h.CHECK['saved'](data)
    r = record['Result']
    q = job['Request']
    sessions = q['Days'][q['warmupSessions']:]
    inv = {d['day']:d['candles'] for d in sessions}
    h.ensure(record['Name']==n and r['strategyVersionSHA256']==version and r['capitalRub']==1000000
             and not r['executionAuthorized'] and not r['validatedOOS'] and len(inv)==328
             and [d['day'] for d in r['days']]==list(inv) and len(r['symbols'])==15
             and r['symbols']==old['symbols'], 'Unexpected trial')
    changes = [a['day'] for a,b in zip(r['days'][:index],old['days'][:index],strict=True) if a!=b]
    h.income(r,q)
    for fill in record['Fills'] or []:
        date = fill['SourceMinute'][:10]
        h.ensure(fill['Scenario'] in h.PROFIT and fill['Arm'] in h.SIDES and date in inv
                 and fill['DataSHA256']==inv[date][fill['Ticker']], 'Wrong minute source')
    totals['fills']+=len(record['Fills'] or [])
    scenarios = [dict(number=n,scenario=s,side=k,**h.verify_arm(record,s,k,totals,tape))
                 for s in h.PROFIT for k in h.SIDES]
    book = dict(number=n,capital=r['capitalRub'],days=len(inv),complete=all(s['complete'] for s in scenarios),
                incompleteEntryDays=h.coverage(r),priorDays=index,changedDays=len(changes))
    for label,score in zip(('base','stress'),(scenarios[0],scenarios[2]),strict=True):
        for field,k in [('net','netRub'),('closed','closes'),('open','remaining'),('first','firstRub'),
                        ('second','secondRub'),('exFive','withoutFiveRub')]:
            book[label+'_'+field] = score[k]
    proof = dict(number=n,source=old['strategyVersionSHA256'],version=version,changed=changes,request=obj['input'],
                 receipt=digest,output=obj['digest'],withFills=record['SHA'])
    return scenarios,book,proof


def verify(src,out,queue,partial):
    totals,tape = Counter(),defaultdict(dict)
    rows,books,proofs,pending = [],[],[],[]
    for n,task in queue.items():
        path = src/(n+'.json.gz')
        if partial and not path.exists():
            pending.append(n)
            continue
        scenarios,book,proof = audit(path,n,task,totals,tape)
        rows.extend(scenarios)
        books.append(book)
        proofs.append(proof)
    h.ensure(books and totals['fills']==totals['formulaFills']+totals['unconditionalFills'],'Unchecked fills')
    for (day,ticker,pin),obs in sorted(tape.items()):
        source = h.CHECK['observations'](h.CHECK['RAW'],day,ticker,pin)
        for at,candle in obs.items():
            h.ensure((source[at].opening,source[at].volume)==candle,'Minute price or volume mismatch')
    totals.update(sourceDays=len(tape),sourceMinutes=sum(map(len,tape.values())))
    for book in books:
        book['passed']=False
    same = [b for b in books if b['changedDays']==0]
    result = dict(target=len(queue),checked=len(books),pending=pending,checks=totals,
                  changed=[b['number'] for b in books if b['changedDays']],filters=h.summarize(same),
                  executionAuthorized=False,validatedOOS=False)
    out.mkdir(mode=0o700,exist_ok=False)
    h.CHECK['write'](out,'scenarios.csv',rows)
    h.CHECK['write'](out,'portfolios.csv',books)
    h.dump(out/'results.json',result)
    h.dump(out/'proofs.json',proofs)
    print('Verified',len(books),'pending',len(pending),'passed',result['filters']['advanced'],flush=True)
    return [b['number'] for b in books]


def run(work,queue):
    binary = work/'original/replay'
    store = work/'guard-inactive'
    archive = FOLDER/'receipts'
    h.ensure(not work.is_relative_to(h.ROOT) and not work.stat().st_mode & 0o077 and
             binary.resolve()==binary and store.resolve()==store and h.sha(binary.read_bytes())==h.BINARY,
             'Expected private r807')
    store.mkdir(mode=0o700,exist_ok=True)
    archive.mkdir(mode=0o700,exist_ok=True)
    for idx,(n,task) in enumerate(queue.items(),1):
        job = task[0]
        path = store/(n+'.json.gz')
        saved = archive/path.name
        if saved.exists():
            save_once(path,saved.read_bytes())
        if not path.exists():
            h.ensure(h.sha(binary.read_bytes())==h.BINARY and shutil.disk_usage(work).free>6<<30,
                     'Calculator or available disk space changed')
            print('Start',n,flush=True)
            proc = subprocess.run([*h.SANDBOX,str(binary)],input=h.wire(job),capture_output=True,
                                  env=dict(h.LIMITS,GOMEMLIMIT='1200MiB'),timeout=3600)
            h.ensure(proc.returncode==0,proc.stderr[:150].decode(errors='replace'))
            obj = dict(input=h.signature(job),output=proc.stdout.decode(),digest=h.sha(proc.stdout))
            save_once(path,gzip.compress(h.wire(obj),mtime=0))
        if saved.exists() and (FOLDER/('checkpoint-%02d'%idx)/'SHA256SUMS').exists() and idx<len(queue):
            continue
        with tempfile.TemporaryDirectory(dir=store) as folder:
            tmp = Path(folder)/'verified'
            ready = verify(store,tmp,queue,True)
            point = FOLDER/('checkpoint-%02d'%len(ready))
            point.mkdir(mode=0o700,exist_ok=True)
            for key in ready:
                name=key+'.json.gz'
                save_once(archive/name,(store/name).read_bytes())
            for name in h.FILES:
                save_once(point/name,(tmp/name).read_bytes())
            paths = [point/f for f in h.FILES]+[archive/(num+'.json.gz') for num in ready]
            save_once(point/'SHA256SUMS',''.join(h.sha(p.read_bytes())+'  '+str(p.relative_to(FOLDER))+'\n'
                                                 for p in paths).encode())


if __name__=='__main__':
    h.ensure(__debug__, 'Enable verification')
    os.umask(0o077)
    if sys.argv[1]=='run':
        run(Path(sys.argv[2]).resolve(),cohort())
    elif sys.argv[1]=='check':
        verify(Path(sys.argv[2]),Path(sys.argv[3]),cohort(),'--partial' in sys.argv[4:])
    else:
        raise SystemExit('Expected run or check')
