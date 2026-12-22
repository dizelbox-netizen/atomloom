"""Measure all three history variants through the original r807 minute data readers."""
from collections import Counter
from contextlib import closing
import csv
import gzip
import json
import os
from pathlib import Path
import subprocess
import sys

sys.path.insert(0,str(Path(__file__).resolve().parents[4]))
from tools.lab_queue.compact_receipts.extended.plan import (
    HERE,DATA,PRIOR,ROOT,ARMS,SANDBOX,LIMITS,cohort,compile_test,selection,extend,ensure,sha,wire,dump)
from tools.lab_queue.compact_receipts.depth import FIELDS_DEPTH
from tools.lab_queue.window_preflight import inspect_loaded_history


def build_reader(work):
    ensure(not work.is_relative_to(ROOT) and not work.stat().st_mode & 0o077,'Private workspace required')
    tree=work/'build/source'
    source=(HERE.parent/'depth_test.go.in').read_text()
    check='q.Policy.HistorySessions!=q.WarmupSessions || q.Policy.WarmupByTicker'
    step='inputs,issue:=loadMinuteSession(context.Background(),q.ArchiveRoot,&terms,q.Policy,d,symbols)'
    ensure(source.count(step)==source.count(check)==1,'Changed original reader')
    source=source.replace(check,'q.WarmupSessions>q.Policy.WarmupLimit() || !q.Policy.Valid()')
    source=source.replace(step, """if i<q.WarmupSessions && q.Policy.WarmupByTicker {
            prior,err=q.Policy.loadWarmupDay(context.Background(),q.ArchiveRoot,&terms,d,symbols,prior)
            if err!=nil {t.Fatal(err)}
            for j,v:=range prior {
                if v.ticker=="" && !terms.certifiedNoTrade(symbols[j],d) {
                    fmt.Printf("unknown,%s,%s\\n", d.Day,symbols[j])
                }
            }
            continue
        }
        """+step)
    path=tree/'internal/formulamarket/rv5_depth_test.go'
    if path.exists():
        ensure(path.read_text()==source,'Unexpected reader')
    else:
        path.write_text(source)
    compile_test(tree,work/'measure','./internal/formulamarket')


def parse(raw):
    data=list(csv.reader(raw.decode().splitlines()))
    grid=[dict(zip(FIELDS_DEPTH,x[1:],strict=True)) for x in data if x[0]=='depth']
    unknown=[x[1:] for x in data if x[0]=='unknown']
    rules={x[1]:max(map(int,x[2:])) for x in data if x[0]=='rule'}
    ensure(len(data)==len(grid)+len(unknown)+len(rules),'Malformed records')
    return grid,unknown,rules


def available(grid):
    return {(x['day'],x['ticker']):(x['today'],int(x['throughEntry'])-int(x['before']),x['closed']) for x in grid}


def writer(path,rows):
    with path.open('x',newline='') as f:
        w=csv.DictWriter(f,fieldnames=list(rows[0]),lineterminator='\n')
        w.writeheader()
        w.writerows(rows)


def measure(work,plans,out,stored=False):
    if not stored:
        build_reader(work)
    groups=cohort()
    bound=json.loads((plans/'plan.json').read_bytes())
    ensure(bound['protocol']==sha((DATA/'PROTOCOL.md').read_bytes()) and bound['calendars']==sha((DATA/'CALENDARS.md').read_bytes()),
           'Protocol changed')
    lookup={(r['arm'],r['group']):r for r in bound['groups']}
    ensure(len(lookup)==len(ARMS)*len(groups),'Incomplete plan')
    out.mkdir(mode=0o700,exist_ok=True)
    profiles=[]
    starts=[]
    for key,group in sorted(groups.items()):
        old,_,ref=parse(gzip.decompress((PRIOR/'depth'/(key+'.csv.gz')).read_bytes()))
        ensure(set(ref)=={x['Number'] for x in group['Cases']},'Missing reference strategy')
        for arm in ARMS:
            plan=selection(plans,arm,key)
            job=extend(group,arm,plan)
            q=job['Request']
            tag=lookup[arm,key]
            ensure(tag['scope']==sha(wire(plan)) and tag['request']==sha(wire(q)),'Input changed')
            name=arm+'-'+key+'.csv.gz'
            if stored:
                payload=(work/name).read_bytes()
            elif (out/name).exists():
                payload=(out/name).read_bytes()
            else:
                proc=subprocess.run([*SANDBOX,str(work/'measure'),'-test.run','^TestRegistryDepth$','-test.timeout','300s'],
                        env=LIMITS,input=wire(job),capture_output=True,timeout=320)
                ensure(proc.returncode==0 and proc.stdout.endswith(b'PASS\n'),
                       (proc.stdout[-220:]+proc.stderr[:200]).decode(errors='replace'))
                payload=gzip.compress(proc.stdout[:-5],mtime=0)
            grid,unknown,rules=parse(gzip.decompress(payload))
            ensure(available(old)==available(grid) and len(grid)==len(old) and rules==ref,'Changed scored bars')
            dest=out/name
            if not dest.exists():
                with dest.open('xb') as f:
                    f.write(payload)
            dates=[d['day'] for d in q['Days'][q['warmupSessions']:]]
            symbols=sorted(q['Days'][-1]['candles'])
            ensure(len(dates)==328 and len(symbols)==15 and all(d<dates[0] for d,t in unknown),'Calendar')
            initial={r['ticker']:int(r['before']) for r in grid if r['day']==dates[0]}
            starts.append(dict(group=key,arm=arm,history=plan['required'],warmup=q['warmupSessions'],retained=plan['retain'],
                     unknownPrefix=wire(Counter(t for d,t in unknown)).decode(),**initial))
            for number,n in rules.items():
                status=inspect_loaded_history(grid,dates,symbols,n,plan['retain'],17)
                start,end=status['missingAtFirst'],status['missingAtLast']
                covered=not (start or end or status['noClose'])
                profiles.append(dict(number=number,arm=arm,group=key,required=n,warmup=q['warmupSessions'],
                       retained=plan['retain'],beforeMin=status['minimumPriorBars'],eligible=status['eligible'],
                       noTrade=status['certifiedClosed'],noClose=len(status['noClose']),
                       shortFirst=len(start),shortLast=len(end),covered=covered,
                       symbols=wire(Counter(sym for miss in end.values() for sym in miss)).decode()))
            print(arm,key[:8],len(rules),len(unknown),initial['OZON'],initial['T'],
                  sum(x['covered'] for x in profiles[-len(rules):]),flush=True)
    report={}
    for arm in ARMS:
        rows=[r for r in profiles if r['arm']==arm]
        ensure(len(rows)==len(set(r['number'] for r in rows))==50,'Lost profile')
        report[arm]=dict(covered=sum(r['covered'] for r in rows),minimumShort=min(r['shortLast'] for r in rows),
                         maximumShort=max(r['shortLast'] for r in rows),noClose=sum(r['noClose'] for r in rows))
    writer(out/'profiles.csv',profiles)
    writer(out/'starts.csv',starts)
    dump(out/'results.json',dict(groups=len(groups),arms=report,executionAuthorized=False,validatedOOS=False))
    print(report)


if __name__=='__main__':
    os.umask(0o077)
    measure(Path(sys.argv[1]).resolve(),Path(sys.argv[2]),Path(sys.argv[3]),'--stored' in sys.argv[4:])
