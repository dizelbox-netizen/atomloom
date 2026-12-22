"""Replay the preregistered RV5 portfolios with the existing r807 offline runner."""
import argparse
from collections import Counter, defaultdict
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
from tools.lab_queue.compact_receipts.extended.plan import (
    DATA, PRIOR, FIRST, ROOT, LIMITS, SANDBOX, cohort, extend, selection,
    certificate, sha, wire, ensure, dump)
from tools.lab_queue.compact_receipts.extended.measure import writer
from tools.lab_queue.compact_receipts.index_gap.replay import save_once
from tools.lab_queue.compact_receipts.index_gap.verify import (
    verify_arm, CHECK, PROFIT, SIDES, REGISTRY, coverage)
from tools.lab_queue.compact_receipts.portfolio_screen import summarize

BINARY='0389587955258b864698027c74b6fa24ca9cd9ad53ce774c9eea537bedc9ac10'
REMAINING_PROTOCOL='772f733f67b410fa31646e6dfbd5e681832153bec31f7f15d2e5e6e2fe2b9110'


def members(data, profiles, remaining):
    ensure(len(profiles)==50 and set(FIRST)<=profiles.keys(),'Missing depth results')
    if not remaining:
        return FIRST
    ensure(sha((data/'remaining/PROTOCOL.md').read_bytes())==REMAINING_PROTOCOL,'Changed follow-up protocol')
    return tuple(sorted(profiles.keys()-set(FIRST),key=int))


def jobs(data, remaining=False):
    plans=data/'plans'
    report=json.loads((plans/'plan.json').read_bytes())
    ensure(report['protocol']==sha((DATA/'PROTOCOL.md').read_bytes()) and report['first']==list(FIRST)
           and report['calendars']==sha((DATA/'CALENDARS.md').read_bytes()),'Protocol changed')
    pins={x['group']:x for x in report['groups'] if x['arm']=='extended'}
    with (data/'measurements/profiles.csv').open() as f:
        profiles={r['number']:r for r in csv.DictReader(f) if r['arm']=='extended'}
    selected=members(data,profiles,remaining)
    queue={}
    for key,group in sorted(cohort().items()):
        plan=selection(plans,'extended',key)
        q=extend(group,'extended',plan)['Request']
        ensure(sha(wire(plan))==pins[key]['scope'] and sha(wire(q))==pins[key]['request'],'Unpinned trial')
        for c in group['Cases']:
            n=c['Number']
            if n not in selected:
                continue
            ensure(n not in queue,'Duplicate strategy')
            profile=profiles[n]
            ensure(profile['group']==key and profile['covered']=='True'
                   and profile['shortFirst']==profile['shortLast']==profile['noClose']=='0','Incomplete history')
            job=dict(Request=q,Cases=[dict(Name=n,Rules=c['Rules'])])
            queue[n]=(job,c['Version'])
    ensure(set(queue)==set(selected),'Missing strategy')
    return {n:queue[n] for n in selected}


def run(work,store,remaining=False):
    ensure(not work.is_relative_to(ROOT) and not work.stat().st_mode & 0o077,'Private workspace required')
    binary=work/'original/replay'
    ensure(binary.resolve()==binary and sha(binary.read_bytes())==BINARY,'Wrong r807 binary')
    queue=jobs(DATA,remaining)
    dest=DATA/'remaining' if remaining else DATA
    ensure(store.is_relative_to(work) and store!=work,'Use a private receipt directory')
    store.mkdir(mode=0o700,parents=True,exist_ok=True)
    for index,name in enumerate(queue,1):
        job,version=queue[name]
        path=store/(name+'.json.gz')
        pin=store/(name+'.pins')
        key=sha(wire([BINARY,job]))
        for f in (pin,path):
            archived=dest/'receipts'/f.name
            if archived.exists() and not f.exists():
                save_once(f,archived.read_bytes())
        existing=path.exists()
        if not path.exists():
            ensure(shutil.disk_usage(work).free>4*1024**3,'Insufficient scratch space')
            ensure(sha(binary.read_bytes())==BINARY,'Changed r807 binary')
            print('Start',name,flush=True)
            proc=subprocess.run([*SANDBOX,str(binary)],capture_output=True,input=wire(job),
                                env=dict(LIMITS,GOMAXPROCS='2',GOMEMLIMIT='1200MiB'),timeout=2700)
            ensure(proc.returncode==0,proc.stderr[:180].decode(errors='replace'))
            data=proc.stdout
            (row,_),=CHECK['saved'](data)
            ensure(row['Name']==name and row['Result']['strategyVersionSHA256']==version,'Strategy changed')
            save_once(pin,wire([key,sha(data)]))
            save_once(path,gzip.compress(data,mtime=0))
        data=gzip.decompress(path.read_bytes())
        ensure(pin.read_bytes()==wire([key,sha(data)]) and sha(binary.read_bytes())==BINARY,'Replay signature')
        print('Calculated',name,flush=True)
        if not existing or index==len(queue) or not (dest/('checkpoint-%02d'%index)/'SHA256SUMS').exists():
            publish(store,queue,dest)


def income(r,req):
    doc=certificate(Path(req['TermsRoot'])/'dividends',req['Policy']['dividendArchiveSHA256'])
    by_symbol=Counter()
    for event in doc['events']:
        by_symbol[event['exDay'],event['ticker']]+=D(event['amountRub'])
    for scenario in PROFIT:
        for side in SIDES:
            symbol=''
            units=0
            for d in r['days']:
                score=d['scenarios'][scenario][side]
                if score['state'] not in ('COMPLETE','OPEN_POSITION'):
                    break
                entitled=units*by_symbol[d['day'],symbol]
                ensure(D(score.get('dividendNetRub',0))==entitled,'Dividend differs from closing position')
                units=score['residualShares']
                symbol=score.get('residualTicker','')
                ensure(bool(units)==bool(symbol),'Unidentified holding')


def check(store,name,job,version,stats,tapes):
    data=gzip.decompress((store/(name+'.json.gz')).read_bytes())
    key=sha(wire([BINARY,job]))
    ensure((store/(name+'.pins')).read_bytes()==wire([key,sha(data)]),'Wrong request or output digest')
    ensure(json.loads(data)['registry']==REGISTRY,'Changed formula registry')
    (row,digest),=CHECK['saved'](data)
    r=row['Result']
    req=job['Request']
    dates=req['Days'][req['warmupSessions']:]
    session={d['day']:d['candles'] for d in dates}
    ensure(row['Name']==name and r['strategyVersionSHA256']==version and r['capitalRub']==1000000 and
           not r['executionAuthorized'] and not r['validatedOOS'] and len(session)==328 and
           [d['day'] for d in r['days']]==list(session) and set(r['symbols'])==set(dates[0]['candles'])
           and len(r['symbols'])==15,'Scope or calendar changed')
    income(r,req)
    for fill in row['Fills'] or []:
        day=fill['SourceMinute'][:10]
        ensure(day in session and fill['Scenario'] in PROFIT and fill['Arm'] in SIDES
               and fill['DataSHA256']==session[day][fill['Ticker']], 'Unpinned execution')
    stats['fills']+=len(row['Fills'] or [])
    missed=coverage(r)
    rows=[]
    for scenario in PROFIT:
        for side in SIDES:
            score=verify_arm(row,scenario,side,stats,tapes)
            rows.append(dict(number=name,scenario=scenario,side=side,skipped=missed,**score))
    book=dict(number=name,capital=r['capitalRub'],days=len(session),complete=all(x['complete'] for x in rows),
              incompleteEntryDays=missed)
    for label,score in zip(('base','stress'),(rows[0],rows[2]),strict=True):
        for k,v in [('net','netRub'),('closed','closes'),('open','remaining'),('first','firstRub'),
                    ('second','secondRub'),('exFive','withoutFiveRub')]:
            book[label+'_'+k]=score[v]
    proof=dict(number=name,strategy=version,request=key,output=sha(data),result=digest,
               resultAndFills=row['SHA'],input=r['inputSHA256'])
    return rows,book,proof


def verify(store,out,queue,partial=False):
    ensure(__debug__,'Do not disable the accounting checks')
    stats=Counter()
    tapes=defaultdict(dict)
    allrows,books,proofs,pending=[],[],[],[]
    for n in queue:
        if partial and not (store/(n+'.json.gz')).exists():
            pending.append(n)
            continue
        rows,book,proof=check(store,n,*queue[n],stats,tapes)
        allrows.extend(rows)
        books.append(book)
        proofs.append(proof)
    ensure(books and stats['fills']==stats['formulaFills']+stats['unconditionalFills'],'Unverified executions')
    for (day,ticker,pin),obs in sorted(tapes.items()):
        source=CHECK['observations'](CHECK['RAW'],day,ticker,pin)
        for at,candle in obs.items():
            ensure((source[at].opening,source[at].volume)==candle,'Source tape mismatch')
    stats.update(sourceDays=len(tapes),sourceMinutes=sum(map(len,tapes.values())))
    result=dict(target=len(queue),checked=len(books),pending=pending,checks=stats,
                filters=summarize(books),executionAuthorized=False,validatedOOS=False)
    out.mkdir(mode=0o700,exist_ok=False)
    writer(out/'scenarios.csv',allrows)
    writer(out/'portfolios.csv',books)
    dump(out/'proofs.json',proofs)
    dump(out/'results.json',result)
    print(wire(result).decode(),flush=True)
    return [x['number'] for x in books]


def publish(store,queue,dest):
    with tempfile.TemporaryDirectory(dir=store) as temp:
        out=Path(temp)/'verified'
        names=verify(store,out,queue,partial=True)
        target=dest/'receipts'
        target.mkdir(mode=0o700,exist_ok=True)
        for name in names:
            for ext in ('.json.gz','.pins'):
                path=name+ext
                save_once(target/path,(store/path).read_bytes())
        snap=dest/('checkpoint-%02d'%len(names))
        snap.mkdir(mode=0o700,exist_ok=True)
        files=['scenarios.csv','portfolios.csv','proofs.json','results.json']
        for path in files:
            save_once(snap/path,(out/path).read_bytes())
        paths=[snap/f for f in files]+[target/(name+ext) for name in names for ext in ('.json.gz','.pins')]
        save_once(snap/'SHA256SUMS',''.join(sha(p.read_bytes())+'  '+str(p.relative_to(dest))+'\n'
                                            for p in paths).encode())


if __name__=='__main__':
    os.umask(0o077)
    ensure(__debug__,'Assertions required')
    cli=argparse.ArgumentParser(description=__doc__)
    cli.add_argument('command',choices=('run','check'))
    cli.add_argument('source',type=Path,help='private workspace for run or receipts for check')
    cli.add_argument('out',type=Path,help='receipt directory for run or new report directory for check')
    cli.add_argument('--remaining',action='store_true',help='use the 46 formulas outside the first cohort')
    cli.add_argument('--partial',action='store_true',help='check only completed cases')
    args=cli.parse_args()
    if args.command=='run':
        ensure(not args.partial,'Only check accepts --partial')
        run(args.source.resolve(),args.out.resolve(),args.remaining)
    else:
        verify(args.source,args.out,jobs(DATA,args.remaining),args.partial)
