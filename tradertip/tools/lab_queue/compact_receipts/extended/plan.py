"""Use the archived r807 planner to extend RV5 warmup on a detached calendar."""
from collections import Counter
from copy import deepcopy
import gzip
import json
import os
from pathlib import Path
import subprocess
import sys

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parents[3]))
from tools.lab_queue.compact_receipts.depth import DATA as PRIOR, grouped, sha, wire, ensure, dump, ROOT
from tools.lab_terminal.storage.stage import stage

DATA=PRIOR.parent/'rv5-extended-2026-12-20'
ARMS=('original','absences','extended')
ABS='5ab7d33e648c336a174d97f3a4f105e6236b1b113f56ccdcf5c559a4e790a209'
BASIS='5249779ae64d09c194b81335f330ec3cd59f7cc6dd5c50571bc732a52e8f43a6'
CUTOFF='2025-12-12'
FIRST=('9184','9193','9289','9301')
LIMITS={'PATH':'/usr/bin:/bin','GOMAXPROCS':'2','GOMEMLIMIT':'900MiB'}
SANDBOX=['nice','-n','17','/usr/bin/sandbox-exec','-p','(version 1)(allow default)(deny network*)(deny file-write*)']


def cohort():
    groups,states=grouped()
    active=tuple(sorted(name for name,ledgers in states.items()
                        if any(x['entries'] for ledger in ledgers for x in ledger.values())))
    ensure(active==FIRST,'Active subset changed')
    return groups


def certificate(path,pin):
    data=(path/(pin+'.json')).read_bytes()
    ensure(sha(data)==pin,'Certificate changed')
    return json.loads(data)


def amendments(req):
    p=req['Policy']
    base=Path(req['TermsRoot'])
    def absences(pin):
        doc=certificate(base/'minute-no-trades',pin)
        return {(day,s):v for day,r in doc['days'].items() for s,v in r.items()}
    old,new=map(absences,(p['noTradesSHA256'],ABS))
    ensure(old.items()<=new.items(),'Earlier absence changed')
    added=new.keys()-old.keys()
    ensure(added and max(day for day,_ in added)<CUTOFF,'Changed scored absence')
    a,b=[certificate(base/'split-basis',pin) for pin in (p['splitBasisSHA256'],BASIS)]
    ensure(all(a[k]==b[k] for k in ('Schema','Ticker','Factor','FirstPostSplitDay'))
           and a['Ticker']=='T' and all(b['Days'][d]==v for d,v in a['Days'].items())
           and set(a['NoTradeDays'])<=set(b['NoTradeDays']),'Changed T split')
    extra=b['Days'].keys()-a['Days'].keys()
    closures=set(b['NoTradeDays'])-set(a['NoTradeDays'])
    ensure(max(extra|closures)<CUTOFF and all((d,'T') in added for d in closures),'Late split amendment')
    return added,dict(oldAbsences=len(old),addedAbsences=dict(sorted(Counter(t for _,t in added).items())),
                      oldBasis=len(a['Days']),addedBasis=len(extra),extraClosedT=sorted(closures),
                      absences=[p['noTradesSHA256'],ABS],basis=[p['splitBasisSHA256'],BASIS])


def variant(group,arm):
    ensure(arm in ARMS,'Unknown calendar')
    clone=deepcopy(group)
    policy=clone['Request']['Policy']
    if arm!='original':
        policy['noTradesSHA256']=ABS
    if arm=='extended':
        policy['splitBasisSHA256']=BASIS
    return clone


def extend(group,arm,plan):
    original=group['Request']
    out=variant(group,arm)
    q=out['Request']
    extra=plan['prefix']
    dates=[d['day'] for d in extra+q['Days']]
    ensure(plan['required']==q['warmupSessions']==q['Policy']['historySessions']
           and plan['reserved']==9 and dates==sorted(set(dates)) and dates[-1]=='2026-12-02'
           and dates[-328]==CUTOFF and 0<len(extra) and all(set(d['candles'])==set(q['Days'][0]['candles'])
           for d in extra),'Unverified prefix')
    q['Days']=extra+q['Days']
    q['warmupSessions']+=len(extra)
    q['Policy']['historySessions']=plan['retain']
    ensure(plan['perTicker']==(q['warmupSessions']>plan['retain']) and plan['retain']<=180
           and q['warmupSessions']<=360,'Bad retention')
    if plan['perTicker']:
        q['Policy']['warmupByTicker']=True
    if arm!='original':
        added,_=amendments(original)
        ensure(not any(d['candles'].get(t) for d in q['Days'] for t in d['candles']
                       if (d['day'],t) in added),'Conflicting candle pin')
    ensure(q['Days'][len(extra):]==original['Days'] and out['Cases']==group['Cases'],'Input drift')
    return out


def compile_test(tree,target,pkg):
    env=dict(os.environ,GOENV='off',GOWORK='off',GOPROXY='off',GOAUTH='off',GOMAXPROCS='2',
             GOTOOLCHAIN='local',TT_OFFLINE='1')
    args=['nice','-n','17','go','test','-c','-p','1','-trimpath','-mod=readonly','-buildvcs=false']
    subprocess.run(args+['-o',str(target),pkg],cwd=tree,env=env,check=True)


def build(work):
    ensure(not work.is_relative_to(ROOT) and not work.stat().st_mode & 0o077,'Private workspace required')
    tree=stage(work/'build')
    subprocess.run([sys.executable,'-EsB',str(PRIOR.parent/'session-inputs-2026-12-16/prepare.py'),str(tree),
                    str(work/'build')],cwd=ROOT,check=True)
    planner=tree/'rv5_plan_test.go'
    planner.write_bytes((HERE/'plan_test.go.in').read_bytes())
    compile_test(tree,work/'plan','.')


def selection(folder,arm,key):
    return json.loads(gzip.decompress((folder/(arm+'-'+key+'.json.gz')).read_bytes()))


def register(work,out,stored=False):
    groups=cohort()
    if not stored:
        build(work)
    out.mkdir(mode=0o700,exist_ok=False)
    records=[]
    info=None
    for key,group in sorted(groups.items()):
        _,pins=amendments(group['Request'])
        ensure(info in (None,pins),'Mixed calendars')
        info=pins
        for arm in ARMS:
            if stored:
                plan=selection(work,arm,key)
            else:
                proc=subprocess.run([*SANDBOX,str(work/'plan'),'-test.run','^TestRV5Plan$','-test.timeout','90s'],
                    env=dict(LIMITS,TT_SCOPE=str(work/'build/scope')),input=wire(variant(group,arm)),
                    capture_output=True,timeout=100)
                ensure(proc.returncode==0 and proc.stdout.endswith(b'PASS\n'),
                       (proc.stdout[-280:]+proc.stderr[:160]).decode(errors='replace'))
                plan=json.loads(proc.stdout[:-5])
            q=extend(group,arm,plan)['Request']
            prefix=plan['prefix']
            payload=gzip.compress(wire(plan),mtime=0)
            (out/(arm+'-'+key+'.json.gz')).write_bytes(payload)
            records.append(dict(group=key,arm=arm,count=len(group['Cases']),start=prefix[0]['day'],
                                previous=plan['required'],warmup=q['warmupSessions'],retained=plan['retain'],
                                perTicker=plan['perTicker'],scope=sha(wire(plan)),request=sha(wire(q))))
            print(key[:8],arm,records[-1]['previous'],q['warmupSessions'],plan['retain'],flush=True)
    dump(out/'plan.json',dict(protocol=sha((DATA/'PROTOCOL.md').read_bytes()),calendars=sha((DATA/'CALENDARS.md').read_bytes()),
                               first=FIRST,changes=info,groups=records,validatedOOS=False,executionAuthorized=False))


if __name__=='__main__':
    os.umask(0o077)
    register(Path(sys.argv[1]).resolve(),Path(sys.argv[2]),'--stored' in sys.argv[3:])
