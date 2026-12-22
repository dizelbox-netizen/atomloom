"""Audit the frozen week using only local Sandbox GETs. Never write id-bearing records."""
import copy
from decimal import Decimal as D
import json
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent/'protection_cycle'))
import audit
from decisions import frames
from weekly_capture import DATA, START, CUT, at, cash, check_journal, ensure, get, source, write
from tools.lab_terminal.storage.stage import SOURCE
from tools.clean_build import build_environment

DOC = DATA.parent/'protection-fills-2026-12-20'
UNIT = D('0.0000001')


def build(root):
    ensure(shutil.disk_usage(root).free > 6*2**30, 'scratch space')
    audit.checked(audit.RELEASE/'dashboard-r807-source.tar.gz', audit.SOURCE_ARCHIVE)
    tree = audit.stage(root/'reader')
    shutil.copyfile(HERE/'cash.go.in', tree/'cashcheck.go')
    shutil.copyfile(HERE/'stdin.go.in', tree/'cashstdin.go')
    env = build_environment(root, audit.baseline.ENV)
    for args in (['vet'], ['build', '-buildvcs=false', '-trimpath', '-o', str(root/'verify')]):
        subprocess.run(['go', *args, '-mod=readonly', '-p', '2', 'cashcheck.go','cashstdin.go'],
                       cwd=tree, env=env, check=True, timeout=300)


def verify(root, groups):
    policy = '(version 1)(allow default)(deny network*)(deny file-write*)'
    p = subprocess.run(['/usr/bin/sandbox-exec','-p',policy,str(root/'verify')],
                       cwd=root, env=dict(PATH='/usr/bin:/bin',GOMAXPROCS='2',TMPDIR=str(root)),
                       input=json.dumps(groups,allow_nan=False).encode(), capture_output=True, timeout=30)
    ensure(p.returncode == 0 and not p.stderr, 'cash verification unavailable')
    return json.loads(p.stdout)


def header(h):
    ensure(h['schema']=='acknowledged-native-order-history-v1' and h['status']=='ready'
           and h['readOnly'] is True and h['recoveryBlocked'] is False and h['truncated'] is False
           and h['legacyRecords']==h['beyondCheckpointBytes']==0 and not h.get('issue')
           and re.fullmatch('[0-9a-f]{64}',h['prefixSHA256']) and h['prefixBytes']>0
           and at(h['capturedAt'])>=max(at(h['checkpointSavedAt']),CUT)
           and len(h['rows'])==h['totalRecordedOrders']>0, 'incomplete order history')
    used = set()
    for r in h['rows']:
        ensure(r['orderId'] and r['id']=='history:'+r['orderId'] and r['orderId'] not in used
               and r['readOnly'] is True and r['feeConfirmed'] is True and r['state']=='full_recorded'
               and not r.get('issue') and r['requestedShares']==r['filledShares']>0
               and r['recordedDeltas']==1 and type(r['isBuy']) is bool
               and at(r['lastRecordedAt'])<=at(h['checkpointSavedAt']), 'incomplete or duplicate order')
        used.add(r['orderId'])
    return h['prefixSHA256'],h['prefixBytes'],h['rows']


def cohort(h, trades, frozen):
    header(h)
    week = [t for t in trades if START<=at(t['entryTime'])<=at(t['exitTime'])<=CUT]
    books = [t for t in week if not t['strategy'].startswith('Sandbox QA ')]
    books.sort(key=lambda t:at(t['entryTime']))
    ensure(len(books)==len(frozen['cases'])==20 and len(week)==25 and frozen['qaExcluded']==5
           and frozen['source']==SOURCE and at(frozen['checked'])==CUT, 'cohort changed')
    by_entry = {}
    for r in h['rows']:
        if not START<=at(r['lastRecordedAt'])<=CUT:
            continue
        ensure(len(r['strategyAllocations'])==1, 'ambiguous allocation')
        a, = r['strategyAllocations']
        key = a['entryDecisionID'],r['isBuy']
        ensure(key not in by_entry and key[0] and a['exit'] is (not r['isBuy'])
               and a['shares']==r['filledShares'], 'duplicate decision side')
        by_entry[key]=r
    pairs = []
    for t in books+[t for t in week if t not in books]:
        d = t['entryDecision']
        rows = [by_entry.pop((d['id'],side),None) for side in (True,False)]
        ensure(all(rows) and all(r['ticker']==t['ticker'] and r['filledShares']==t['qty']
               and r['lastRecordedAt']==t[k] for r,k in zip(rows,('entryTime','exitTime'),strict=True)),
               'missing or unrelated order')
        if t not in books:
            continue
        case = frozen['cases'][len(pairs)]
        link, origin = t['strategyLink'], d['strategyOrigin']
        flow = t['cashFlow']
        ensure((at(d['at']),at(t['entryTime']),at(t['exitTime']))==tuple(at(case[k]) for k in ('decision','opened','closed'))
               and d['id']==link['entryDecisionId'] and d['strategy']==t['strategy']
               and origin['strategyNumber']==case['number']==link['strategyID']
               and origin['strategyRevisionID']==link['revision'] and case['index']==len(pairs)+1
               and t['qty']==case['qty'] and case['ticker']==t['ticker']
               and flow['Events']==flow['NativeEvents']==2
               and all(D(case[k])==v for k,v in cash(t).items())
               and D(case['paid'])==D(str(flow['EntryNotionalRub'])).quantize(UNIT)
               and D(case['sold'])==D(str(flow['ExitNotionalRub'])).quantize(UNIT), 'frozen trade mismatch')
        pairs.append(dict(trade=t,rows=rows))
    ensure(not by_entry, 'unmatched execution')
    return pairs


def fetch(frozen):
    ensure(source()==SOURCE, 'Sandbox source mismatch')
    h = get('orders')['recordedHistory']
    trades = get('analytics/trades')
    check_journal(trades,get('analytics?group=strategy'))
    again = get('orders')['recordedHistory']
    ensure(header(h)==header(again) and source()==SOURCE, 'unstable Sandbox data')
    return h,trades,cohort(h,trades,frozen)


def collect(pairs):
    by_id = {p['trade']['entryDecision']['id']:i for i,p in enumerate(pairs)}
    bounds = [(at(p['trade']['entryTime']),at(p['trade']['exitTime']),p['trade']['ticker']) for p in pairs]
    active, found, seen = {}, {}, set()
    for t,x in frames():
        if x['Digest'] in seen:
            continue
        seen.add(x['Digest'])
        if x.get('RecordingGap'):
            gap=x['RecordingGap']
            ensure(not any(at(gap['FirstAt'])<=b and at(gap['LastAt'])>=at(p['trade']['entryDecision']['at'])
                           for p,(_,b,_) in zip(pairs,bounds,strict=True)), 'recording gap')
        k=(x['Session'],x['Cycle'])
        if x['Stage']=='decision':
            ensure(k not in active, 'duplicate cycle')
            active[k]=([],[])
        if k not in active:
            continue
        cycle,links=active[k]
        cycle.append(x)
        if x['Stage']=='execution_candidates':
            for a in x['Actions'] or []:
                if a['IsBuy']:
                    i=by_id.get((a.get('entryDecision') or {}).get('id'))
                    if i is not None:
                        links.append((i,True))
                elif not a['Short'] and not a['Cover']:
                    links.extend((i,False) for i,(start,end,name) in enumerate(bounds)
                                 if start<=t<=end and a['Ticker']==name)
        if x['Stage']=='cycle_end':
            del active[k]
            if links:
                ensure(len(links)==1 and links[0] not in found,'ambiguous order path')
                found[links[0]]=cycle
    ensure(not any(links for _,links in active.values()) and len(found)==2*len(pairs), 'incomplete order paths')
    return found


def path(cycle,t,buy):
    labels=['decision','after_rebalance','execution_candidates']+['adaptive_sizing']*buy+[
            'execution_outcome','execution_outcome','cycle_end']
    ensure([r['Stage'] for r in cycle]==labels, 'incomplete action path')
    d,_,candidate=cycle[:3]
    attempt,response,end=cycle[-3:]
    for i,r in enumerate(cycle):
        ensure(all(r[k] and r[k]==d[k] for k in ('Session','Cycle','CodeID'))
               and r['Sequence']==d['Sequence']+i and (not i or (r['Previous']==cycle[i-1]['Digest']
               and at(r['At'])>=at(cycle[i-1]['At']))), 'unrelated or unordered cycle')
    ensure(candidate['ActionIndex']==-1 and attempt['ActionIndex']==response['ActionIndex']==0
           and all(len(r['Actions'])==1 for r in (candidate,attempt,response))
           and attempt['Outcome']=='placement_attempt' and response['Outcome']=='placement_returned_success'
           and response['Actions']==attempt['Actions'], 'inconsistent order outcome')
    a=candidate['Actions'][0]
    sent=attempt['Actions'][0]
    ensure(a['Ticker']==t['ticker'] and a['Shares']==t['qty'] and a['IsBuy'] is buy
           and not a['Cover'] and not a['Short'], 'side or quantity')
    cfg=d['Envelope']['Input']['Config']
    fill=at(t['entryTime'] if buy else t['exitTime'])
    ensure(at(attempt['At'])<=fill<=CUT, 'fill before submission')
    if buy:
        ensure(a['entryDecision']==t['entryDecision'] and at(a['entryDecision']['at'])==at(d['At'])
               and all(a.get(k)==sent.get(k) for k in a.keys()|sent.keys() if k not in ('Reason','StopDist')),
               'changed buy after sizing')
    else:
        ensure(a==sent and a['Reason']==t['reason'] and cfg['Manual'] is False and cfg['PanicStopPct']==.02
               and d['Envelope']['Input']['State']['Positions'][t['ticker']]==t['qty']
               and at(t['entryTime'])<=at(d['At']), 'sale mismatch')
    return dict(candidate=at(candidate['At']).isoformat(),attempt=at(attempt['At']).isoformat(),
                returned=at(response['At']).isoformat(),fill=fill.isoformat())


def result(t,case,cycles):
    buy,sale=[path(cycles[side],t,side) for side in (True,False)]
    a=cycles[False][2]['Actions'][0]
    reason=t['reason']
    qty=t['qty']
    r=dict(index=case['index'],ticker=case['ticker'],number=case['number'],qty=qty,
           buy=buy,sale=sale,net=case['net'],fees=case['fees'])
    price=D(case['sold'])/qty
    if reason.startswith('Проактивная фиксация'):
        kind='profitLock'
        limit=D(str(a['Price']))
        ensure(not a['EODExit'] and a.get('positionLifeId') and price>=limit>0
               and limit%D(case['tick'])==0 and '№'+str(case['number'])+' ·' in reason, 'invalid protective limit')
        r.update(limit=str(limit),aboveLimit=str((price-limit)*qty))
    elif reason.startswith('панический стоп'):
        kind='stop'
        m=re.fullmatch(r'панический стоп: broker_l1_bid ([0-9.]+), время ([-:0-9TZ.]+)',reason)
        ensure(m and a['EODExit'] and a['Price']==0, 'missing stop quote')
        bid,clock=D(m[1]),at(m[2])
        paid=D(case['paid'])
        threshold=paid*D('.02')
        slip=bid*qty-D(case['sold'])
        excess=paid-threshold-bid*qty
        ensure(at(buy['fill'])<clock<=at(sale['candidate']) and bid>0 and excess>=0
               and threshold+excess+slip+D(case['fees'])==-D(case['net']), 'stop breakdown')
        r.update(bid=str(bid),quote=clock.isoformat(),threshold=str(threshold),
                 beyondAtQuote=str(excess),afterQuote=str(slip))
    else:
        ensure('формул' in reason.lower() and not a['EODExit'] and a['Price']>0,'unknown exit')
        kind='formula'
    ensure(kind==case['exit'],'exit category')
    return dict(**r,kind=kind,price=str(price.normalize()))


def reject_tests(root,h,trades,frozen,pairs,cycles):
    # Deliberate in-memory corruptions only. Require rejection for the specific reason.
    blocked=[]
    def reject(label,fn):
        try:
            fn()
        except ValueError:
            blocked.append(label)
        else:
            raise ValueError('accepted '+label)
    for key,value in [('schema','old'),('readOnly',False),('status','missing'),('recoveryBlocked',True),
                      ('beyondCheckpointBytes',1),('legacyRecords',1),('truncated',True),('issue','x'),
                      ('prefixSHA256',''),('prefixBytes',0),('totalRecordedOrders',len(h['rows'])+1)]:
        reject(key,lambda:header(dict(h,**{key:value})))
    for key,value in [('feeConfirmed',False),('state','partial_recorded'),('recordedDeltas',2),
                      ('filledShares',0),('issue','unknown'),('readOnly',False)]:
        changed=copy.deepcopy(h)
        changed['rows'][0][key]=value
        reject('row_'+key,lambda:header(changed))
    changed=copy.deepcopy(h)
    changed['rows'][1]=changed['rows'][0]
    reject('duplicate',lambda:header(changed))
    for key in ('missing','extra','allocation','wrongSide'):
        changed=copy.deepcopy(h)
        row=next(r for r in changed['rows'] if r['orderId']==pairs[0]['rows'][1]['orderId'])
        if key=='missing':
            changed['rows'].remove(row)
        elif key=='extra':
            changed['rows'].append(dict(row,id='history:dummy',orderId='dummy'))
        elif key=='allocation':
            row['strategyAllocations']*=2
        else:
            row['strategyAllocations'][0]['exit']=False
        changed['totalRecordedOrders']=len(changed['rows'])
        reject(key,lambda:cohort(changed,trades,frozen))

    groups=[pairs]
    expected=[['exact']*len(pairs)]
    for key,stage in [('fee','cash'),('notional','cash'),('newOrder','cash'),('price','order'),
                      ('oldEntry','allocation'),('revision','allocation'),('strategy','allocation'),
                      ('time','sale'),('reason','sale'),('swap','order'),('digest','journal'),
                      ('repeat','origin'),('decision','origin'),('reuse','order')]:
        p=copy.deepcopy(pairs[0])
        r=p['rows'][1]
        a=r['strategyAllocations'][0]
        if key=='fee': r['reportedCommissionRUB']+=.01
        if key=='notional':
            r['notionalRUB']+=1
            r['averageFillPrice']=r['notionalRUB']/r['filledShares']
        if key=='newOrder': r['orderId']='other'
        if key=='price': r['averageFillPrice']+=.01
        if key=='oldEntry': a['entryDecisionID']=pairs[1]['trade']['entryDecision']['id']
        if key=='revision': a['strategyRevisionID']='other'
        if key=='strategy': a['strategyNumber']+=1
        if key=='time': r['lastRecordedAt']=p['trade']['entryTime']
        if key=='reason': r['lastFillReason']='other'
        if key=='swap': p['rows'].reverse()
        if key=='digest': p['trade']['cashFlow']['Digest']=''
        if key=='decision': p['trade']['entryDecision']['score']+=1
        if key=='reuse': r['orderId']=p['rows'][0]['orderId']
        groups.append([p,p] if key=='repeat' else [p])
        expected.append(['exact',stage] if key=='repeat' else [stage])
        blocked.append('cash_'+key)
    ensure(verify(root,groups)==expected,'cash replay or negative test failure')

    for key in ('cycle','code','index','answer','attempt','position','partial','side','price','reason',
                'time','hash','life','missing','duplicate','size'):
        i=4
        c=copy.deepcopy(cycles[i,False])
        t=pairs[i]['trade']
        if key=='cycle': c[-2]['Cycle']='other'
        if key=='code': c[-3]['CodeID']='other'
        if key=='index': c[-3]['ActionIndex']=1
        if key=='answer': c[-2]['Outcome']='placement_unknown'
        if key=='attempt': c[-3]['Outcome']='placement_returned_success'
        if key=='position': c[0]['Envelope']['Input']['State']['Positions'][t['ticker']]=0
        if key=='partial': c[-2]['Actions'][0]['Shares']-=1
        if key=='side': c[-2]['Actions'][0]['IsBuy']=True
        if key=='price': c[-2]['Actions'][0]['Price']+=1
        if key=='reason': c[2]['Actions'][0]['Reason']=''
        if key=='time': c[-3]['At']=c[-1]['At']
        if key=='hash': c[-2]['Previous']=''
        if key=='life': c[-3]['Actions'][0]['positionLifeId']='other'
        if key=='missing': del c[-2]
        if key=='duplicate': c.insert(-2,c[-3])
        if key=='size': c[2]['Actions']*=2
        reject('path_'+key,lambda:path(c,t,False))
    return sorted(blocked)


def capture():
    frozen=audit.read('trades.json')
    h,trades,pairs=fetch(frozen)
    cycles=collect(pairs)
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-cash.') as folder:
        root=Path(folder)
        build(root)
        tests=reject_tests(root,h,trades,frozen,pairs,cycles)
    rows=[result(p['trade'],case,{side:cycles[i,side] for side in (True,False)})
          for i,(p,case) in enumerate(zip(pairs,frozen['cases'],strict=True))]
    ensure(header(get('orders')['recordedHistory'])==header(h) and source()==SOURCE,
           'Sandbox history changed before completion')
    return dict(through=CUT.isoformat(),environment='SANDBOX',source=SOURCE,
                executionAuthorized=False,installed=False,validatedOOS=False,
                weeklyOrders=50,excludedTestOrders=10,exactCashPairs=len(pairs),negativeTests=tests,rows=rows)


if __name__=='__main__':
    output=capture()
    write(Path(sys.argv[1])/'fills.json',output)
    print('Сверены сделки',len(output['rows']),'и отказы',len(output['negativeTests']))
