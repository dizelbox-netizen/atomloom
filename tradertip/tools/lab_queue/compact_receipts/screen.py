"""Read-only long-only screening. Index discovery, one roster pass, then signed pages by primary key."""
from collections import Counter,defaultdict
from contextlib import closing
from decimal import Decimal as D
from pathlib import Path
from time import monotonic
import hashlib,json,sqlite3,sys,csv

ROOT=Path(__file__).resolve().parents[3]
sys.path.insert(0,str(ROOT/'tools/formula_search'))
from catalog import current_cards,REGISTRY,CARDS,readonly
INDEX_QUERY="""SELECT trial,json_extract(receipt,'$.totals."double-cost-delay".formula')
 FROM factory_minute_screen INDEXED BY lab_minute_catalog_v1
 WHERE json_valid(receipt) AND rowid<=?"""
PROFIT=('base','double-cost-delay')

def ensure(x,why):
    if not x:raise ValueError(why)
def sha(raw):return hashlib.sha256(raw).hexdigest()
def read(db,sql,args=()):return db.execute(sql,args).fetchone()
def wire(d):return json.dumps(d,sort_keys=True,separators=(',',':'),ensure_ascii=False).encode()
def amount(x):
    v=D(str(x));ensure(v.is_finite(),'finite');return v
def dump(p,v):p.write_text(json.dumps(v,indent=2,ensure_ascii=False,default=str)+'\n')

def discover(db,limit,current):
    stats=Counter()
    # Avoid 1 unindexed history scan per pair. Keep losers for recency checks.
    selected=set()
    for key,raw in db.execute(INDEX_QUERY,(limit,)):
        stats['indexed']+=1
        if not raw:continue
        obj=json.loads(raw)
        if any(amount(obj.get(k) or 0)>0 for k in ('observedNetRub','withMarksNetRub')):selected.add(key)
    stats['positiveIndexRows']=len(selected)
    keys=set()
    for key in sorted(selected):
        idea,ticker=read(db,'SELECT idea,ticker FROM factory_minute_screen WHERE trial=?',(key,))
        if idea in current and ticker:keys.add((idea,ticker))
    stats['candidatePairs']=len(keys)
    rows=defaultdict(list)
    # Rowid sequence is frozen independently of active queue writes.
    for idea,sym,trial,version,pin in db.execute('SELECT idea,ticker,trial,version,sha256 FROM factory_minute_screen WHERE rowid<=?',(limit,)):
        stats['allRows']+=1
        if (idea,sym) not in keys:continue
        meta=read(db,'SELECT julianday(recorded_at),specification,result_sha256 FROM trial WHERE id=?',(trial,))
        ensure(meta and meta[0] and meta[2]==pin,'trial link')
        rows[(idea,sym)].append((meta[0],trial,meta[1],pin,version))
    ensure(stats['allRows']==stats['indexed'] and len(rows)==len(keys),'incomplete expression index or discovery')
    return rows,stats

def latest(db,idea,sym,rows):
    for _,trial,spec,pin,version in sorted(rows,reverse=True):
        raw,h=read(db,'SELECT document,sha256 FROM specification WHERE id=? AND length(document) BETWEEN 1 AND 4194304',(spec,))
        ensure(sha(raw)==h,'spec hash')
        a=json.loads(raw)
        ensure(a['id']==spec and a['ideaID']==idea and a['ticker']==sym and a['strategyVersionSHA256']==version,'spec identity')
        p=a['policy'];policy=p['execution']
        if policy.get('allowShort',policy.get('AllowShort',False)):continue
        ensure(p['dataKind']=='PREVIOUSLY_VIEWED_HISTORY' and a['executionAuthorized'] is False and a['validatedOOS'] is False,'data kind')
        raw,=read(db,'SELECT receipt FROM factory_minute_screen WHERE trial=? AND length(receipt) BETWEEN 1 AND 8388608',(trial,))
        ensure(sha(raw)==pin,'result hash')
        r=json.loads(raw)
        ensure(r['protocolSHA256']==h and r['trialID']==trial and r['ideaID']==idea and r['ticker']==sym
          and r['strategyVersionSHA256']==version and r['executionAuthorized'] is False and r['validatedOOS'] is False,'result identity')
        dates=[d['day']for d in r['days']]
        ensure(dates==p['days'] and len(dates)>0 and dates==sorted(set(dates)),'calendar')
        return r,policy,pin
    return None

def arm(r,key):
    score=r['totals'][key]['formula'];n=len(r['days'])
    if score.get('completeSessions',0)+score.get('markedSessions',0)!=n:return None
    prev=D(0);profits=[];closed=0;exits=[];entries=[]
    for d in r['days']:
        v=d['scenarios'][key]['formula']
        if v['state'] not in ('COMPLETE','OPEN_POSITION') or v.get('netRub') is None:return None
        if v.get('residualShares') and v.get('markedNetRub') is None:return None
        mark=amount(v.get('markedNetRub',0))
        profits.append(amount(v['netRub'])+mark-prev)
        prev=mark;closed+=v.get('closed',0)
        if v.get('entries'):entries.append(d['day'])
        if v.get('closed'):exits.append(d['day'])
    net=sum(profits)
    ensure(closed==score['closed'] and net==amount(score['observedNetRub'])+prev,'net or closes')
    if score.get('withMarksNetRub') is not None:ensure(net==amount(score['withMarksNetRub']),'mark')
    first=sum(profits[:n//2]);last=net-first;cut=sum(sorted(profits)[:-5])
    return dict(net=net,first=first,second=last,exFive=cut,closed=closed,open=v.get('residualShares',0),
        entryDays=entries,exitDays=exits,eligible=n>=120 and closed>=20 and not v.get('residualShares',0) and min(first,last,cut)>0)

def run(frozen,out):
    start=monotonic();current=current_cards()
    bound=json.loads((frozen/'bound.json').read_bytes());ensure(sha((frozen/'PROTOCOL.md').read_bytes())==bound['protocol'],'protocol')
    now={idea:v for idea,v in current.items()}
    if (frozen/'current.json').exists():current=json.loads((frozen/'current.json').read_bytes())
    else:dump(out/'current.json',dict(sorted(now.items())))
    with closing(readonly(REGISTRY)) as db:
        db.execute('pragma query_only=on');db.execute('pragma temp_store=memory')
        rows,stats=discover(db,bound['limit'],current)
        ensure(stats['allRows']==bound['total'],'changed ledger')
        print('discovery',dict(stats),round(monotonic()-start,2),flush=True)
        results=[];reject=[];origins=[]
        for (idea,sym),history in sorted(rows.items()):
            try:
                got=latest(db,idea,sym,history)
                if not got:stats['noLong']+=1;continue
                r,policy,pin=got
                origins.append(pin)
                a,b=[arm(r,key)for key in PROFIT]
                if a is None or b is None:stats['incomplete']+=1;continue
                if min(a['net'],b['net'],a['closed'],b['closed'])<=0:stats['notBothPositive']+=1;continue
                cap=amount(policy.get('CapitalRub',policy.get('capitalRub',0)))
                order=amount(policy.get('OrderRub',policy.get('orderRub',0)))
                ensure(cap>0 and order>0,'capital')
                number,revision=current[idea]
                card=json.loads((CARDS/(idea+'.json')).read_bytes());ensure(card['id']==idea,'card link')
                stats['bothPositive']+=1
                over=a['net']*100>8*cap;stats['over8']+=int(over)
                passed=over and a['eligible'] and b['eligible']
                stats['advance']+=int(passed)
                results.append(dict(idea=idea,number=number,revision=revision,symbol=sym,trial=r['trialID'],pin=pin,
                    version=r['strategyVersionSHA256'],start=r['days'][0]['day'],end=r['days'][-1]['day'],days=len(r['days']),
                    capital=cap,order=order,base=a,stress=b,over8=over,advance=passed))
            except (ValueError,KeyError,TypeError,ArithmeticError) as err:
                reject.append([current[idea][0],sym,type(err).__name__,str(err)[:70]])
        stats['rejected']=len(reject)
        ensure(sum(stats[k]for k in ('bothPositive','notBothPositive','incomplete','noLong','rejected'))==stats['candidatePairs'],'counts')
    rows=sorted(results,key=lambda r:(-r['stress']['net']/r['capital'],r['number'],r['symbol']))
    dump(out/'pairs.json',rows);dump(out/'reject.json',reject)
    report=dict(counts=dict(stats),originSHA=sha(wire(origins)),protocol=bound['protocol'],current=len(current),executionAuthorized=False,validatedOOS=False)
    dump(out/'screen.json',report)
    print(report,round(monotonic()-start,2),flush=True)
if __name__=='__main__':run(Path(sys.argv[1]),Path(sys.argv[2]))
