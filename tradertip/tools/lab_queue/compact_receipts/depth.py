"""Measure M15 depth for the failed RV5 cohort with the original r807 archive readers."""
from collections import Counter
from contextlib import closing
import csv
import gzip
import json
import os
from pathlib import Path
import subprocess
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parents[2]))
from tools.lab_queue.compact_receipts.index_gap.replay import DATA, FIELDS
from tools.lab_queue.compact_receipts.screen import ROOT, REGISTRY, PROFIT, readonly, ensure, sha, wire, dump
from tools.lab_queue.window_preflight import inspect_loaded_history
from tools.lab_terminal.storage.stage import stage

REASON = 'До конца окна входа индикатор не накопил достаточно свечей.'
FIELDS_DEPTH = ('day','ticker','priorSessions','before','throughEntry','today','closed')


def grouped():
    groups = {}
    failures = {}
    with (DATA/'delta/stops.csv').open(encoding='utf-8-sig') as f:
        rows=[row for row in csv.DictReader(f) if row['base_reason']==REASON]
    with closing(readonly(REGISTRY)) as db:
        db.execute('PRAGMA query_only=ON')
        for row in rows:
            receipt,h,document,pin,formula,version = db.execute("""
                SELECT f.receipt,t.result_sha256,s.document,s.sha256,i.document,i.sha256
                FROM factory_minute_screen f JOIN trial t ON t.id=f.trial
                JOIN specification s ON s.id=t.specification JOIN specification i ON i.id=f.idea
                WHERE f.rowid=? AND f.ticker=''""",(row['rowid'],)).fetchone()
            ensure(sha(receipt)==h==row['receipt'] and sha(document)==pin and sha(formula)==version,
                   'Digest mismatch')
            r,s,c=map(json.loads,(receipt,document,formula))
            ensure(c['strategyVersionSHA256']==s['strategyVersionSHA256']==r['strategyVersionSHA256']==row['version']
                   and s['ideaID']==r['ideaID'] and r['protocolSHA256']==pin and c['title'].startswith('RV5-')
                   and not r['executionAuthorized'] and not r['validatedOOS'], 'Version or scope mismatch')
            p=s['policy']
            dates=p['days']
            ensure([d['day'] for d in s['inventory']]==p['warmupDays']+dates and
                   [d['day'] for d in r['days']]==dates and dates[-1]=='2026-12-02', 'Calendar mismatch')
            rules={k:c[k] for k in FIELDS}
            key=sha(wire([s['inventory'],p['execution'],rules['universeFormula']]))
            request=dict(Policy=p['execution'],Days=s['inventory'],warmupSessions=len(p['warmupDays']),
                         ArchiveRoot=str(ROOT/'ai_strategy_data/raw'),TermsRoot=str(ROOT/'data/archive/lab-minute-panel/terms'))
            group=groups.setdefault(key,dict(Request=request,Cases=[]))
            ensure(request==group['Request'],'Changed request')
            number=row['number']
            group['Cases'].append(dict(Number=number,Version=row['version'],Rules=rules))
            failures[number]=[{d['day']:d['scenarios'][cost]['formula'] for d in r['days']} for cost in PROFIT]
    ensure(len(rows)==len(failures)==50 and len(groups)==7,'Unexpected RV5 cohort')
    return groups,failures


def compile_reader(work):
    ensure(not work.is_relative_to(ROOT) and not work.stat().st_mode & 0o077,'Private directory required')
    tree=stage(work/'depth')
    path=tree/'internal/formulamarket/registry_depth_test.go'
    with path.open('xb') as f:
        f.write((HERE/'depth_test.go.in').read_bytes())
    binary=work/'depth/read'
    env=dict(os.environ,GOENV='off',GOWORK='off',GOPROXY='off',GOAUTH='off',GOMAXPROCS='2',
             GOTOOLCHAIN='local',TT_OFFLINE='1')
    subprocess.run(['nice','-n','17','go','test','-c','-p','1','-trimpath','-mod=readonly',
                    '-o',str(binary),'./internal/formulamarket'],cwd=tree,env=env,check=True)
    return binary


def run(src, dest, stored=False):
    groups,failures=grouped()
    if not stored:
        binary=compile_reader(src)
    dest.mkdir(mode=0o700,exist_ok=False)
    summary=[]
    exceptions=[]
    for key,group in sorted(groups.items()):
        name=key+'.csv.gz'
        if stored:
            raw=gzip.decompress((src/name).read_bytes())
        else:
            proc=subprocess.run(['nice','-n','17','/usr/bin/sandbox-exec','-p',
                '(version 1)(allow default)(deny network*)(deny file-write*)',
                str(binary),'-test.run','^TestRegistryDepth$','-test.timeout','300s'],input=wire(group),
                capture_output=True,env={'PATH':'/usr/bin:/bin','GOMAXPROCS':'2','GOMEMLIMIT':'768MiB'},timeout=320)
            ensure(proc.returncode==0 and proc.stdout.endswith(b'PASS\n'),
                   (proc.stdout[-250:]+proc.stderr[:180]).decode(errors='replace'))
            raw=proc.stdout[:-5]
        (dest/name).write_bytes(gzip.compress(raw,mtime=0))
        data=list(csv.reader(raw.decode().splitlines()))
        rules={row[1]:max(map(int,row[2:])) for row in data if row[0]=='rule'}
        grid=[dict(zip(FIELDS_DEPTH,row[1:],strict=True)) for row in data if row[0]=='depth']
        req=group['Request']
        n=req['warmupSessions']
        dates=[r['day'] for r in req['Days'][n:]]
        symbols=sorted(req['Days'][n]['candles'])
        ensure(set(rules)=={c['Number'] for c in group['Cases']} and len(data)==len(rules)+len(grid),'Malformed grid')
        for number,needed in rules.items():
            audit=inspect_loaded_history(grid,dates,symbols,needed,n,17)
            short=audit['missingAtLast']
            counts=Counter(sym for row in short.values() for sym in row)
            peak=max(max(row.values()) for row in short.values())
            base,stress=[{day for day,v in ledger.items() if v.get('reason')==REASON}
                         for ledger in failures[number]]
            for cost,ledger,reported in zip(PROFIT,failures[number],(base,stress),strict=True):
                ensure(reported <= short.keys(), 'Unexplained reported deficit')
                for day in sorted(short.keys()-reported):
                    state=ledger[day]
                    exceptions.append(dict(number=number,scenario=cost,day=day,missing=wire(short[day]).decode(),
                                           state=state['state'],entries=state['entries'],closed=state['closed'],
                                           ticker=state.get('residualTicker',''),shares=state['residualShares']))
            summary.append(dict(number=number,group=key,history=n,required=needed,first=min(short),
                                shortDays=len(short),baseDays=len(base),stressDays=len(stress),
                                matchedBoth=set(short)==base==stress,peakDeficit=peak,
                                unavailable=len(audit['noClose']),symbols=wire(counts).decode()))
        print(key[:12],n,len(rules),len(grid),flush=True)
    summary.sort(key=lambda r:int(r['number']))
    for path,rows in [('profiles.csv',summary),('differences.csv',exceptions)]:
        if rows:
            with (dest/path).open('x',newline='') as f:
                w=csv.DictWriter(f,fieldnames=list(rows[0]),lineterminator='\n')
                w.writeheader()
                w.writerows(rows)
    stats=dict(groups=len(groups),profiles=len(summary),bothCalendars=sum(x['matchedBoth'] for x in summary),
               differences=Counter(x['state'] for x in exceptions),
               noClose=sum(x['unavailable'] for x in summary),executionAuthorized=False,validatedOOS=False)
    dump(dest/'results.json',stats)
    print(stats)


if __name__=='__main__':
    os.umask(0o077)
    run(Path(sys.argv[1]).resolve(),Path(sys.argv[2]),'--stored' in sys.argv[3:])
