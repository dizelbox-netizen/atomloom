"""Read-only coverage by elapsed exposure. Baseline and new samples never mix."""
from collections import Counter
from datetime import datetime
from functools import lru_cache
from pathlib import Path
from decimal import Decimal as D
import sys,json,re

HERE=Path(__file__).resolve().parent
ROOT=HERE.parents[2]
sys.path[:0]=[str(HERE),str(ROOT)]
from tools.lab_terminal.decision_audit.audit import get,at,cash,check_journal,ensure,MSK,FORWARD
from tools.lab_terminal.proactive_week.weekly_capture import START,CUT,DATA,RELEASE
from tools.lab_terminal.storage.stage import SOURCE
from events import frames,observe,exit_kind
from exposure import coverage,candles,FIELDS
EV=DATA.parent
DOC=EV/'protection-forward-2026-12-21'
VALUATION='нет подтверждённой оценки капитала для дневного лимита убытка'


def check_status(status):
    ensure(status['readOnly'] and not status['executionAuthorized'] and status['environment']=='SANDBOX'
           and status['engineAvailable'] and status['sourceSHA256']==SOURCE,'expected r807 sandbox')
    ensure(not status['truncated'] and len(status['restrictions'] or [])==status['totalRestrictions'],'incomplete restrictions')
    codes={r['code'] for r in status['restrictions'] or [] if r['scope']=='*'}
    pending=bool(status.get('proactiveBudgetPending'))
    waiting=status.get('proactiveBudgetReason')==VALUATION
    blocked='PROACTIVE_BUDGET_BLOCKED' in codes
    closed='SESSION_SCHEDULE_CLOSED' in codes
    ensure(not pending or (waiting and blocked),'inconsistent valuation')
    return dict(manual=status['manual'],sessionClosed=closed,entryBudgetBlocked=blocked,awaitingValuation=waiting,
                preopenPending=pending,reviewValuation=waiting and not (closed and pending),restrictions=status['totalRestrictions'])


def settled(t):
    amounts=cash(t)
    entry,end=at(t['entryTime']),at(t['exitTime'])
    cf=t['cashFlow']
    d=t['entryDecision']
    link=t['strategyLink']
    origin=d['strategyOrigin']
    ensure(t['qty']>0 and not cf['Short'] and d['buy'] and t['ticker']==d['ticker'] and not t.get('entryDecisionIssue')
           and d['id'] and d['id']==link['entryDecisionId'] and origin['strategyNumber']==link['strategyID']
           and origin['strategyRevisionID']==link['revision'],'unlinked strategy')
    # Multi-fill trades require a separate share timeline. Never count the final
    # size retroactively during an interval when the size may have been different.
    exact=cf['Events']==cf['NativeEvents']==2 and at(cf['FirstAt'])==entry<end==at(cf['LastAt'])
    return dict(begin=entry,end=end,ticker=t['ticker'],qty=t['qty'],closed=True,exact=exact,
                number=link['strategyID'],exit=exit_kind(t['reason']),**amounts)


def current(portfolio,agent,now):
    ensure(portfolio['sandbox'] and portfolio['live'] and at(portfolio['validUntil'])>now,'portfolio is stale')
    def index(seq):
        rows={p['ticker']:p['qty'] for p in seq or []}
        ensure(len(rows)==len(seq or []),'duplicate ticker')
        return rows
    ensure(index(portfolio['positions'])==index(agent['positions']),'position snapshots differ')
    positions=[]
    for p in agent['positions']:
        ensure(p['qty']>0 and p['owner']=='engine' and re.fullmatch('[A-Z0-9-]{1,20}',p['ticker']),'unverified position')
        begin=at(p['entryTime'])
        ensure(begin<now and begin.year>=2026,'open time')
        positions.append(dict(begin=begin,end=now,qty=p['qty'],ticker=p['ticker'],closed=False,exit=None,exact=False))
    return positions


def collect(history=False):
    status=check_status(get('execution/status'))
    first=get('agent/positions')
    trades=get('analytics/trades')
    check_journal(trades,get('analytics?group=strategy'))
    portfolio=get('portfolio?poll=1')
    second=get('agent/positions')
    now=datetime.now(MSK)
    ensure(now>=FORWARD,'forward boundary')
    held=current(portfolio,first,now)
    ensure(held==current(portfolio,second,now) and first['orders']==second['orders'],'holdings changed')
    start,cut=(START,CUT) if history else (FORWARD,min(now,at(first['time']),at(second['time']),at(portfolio['retrievedAt'])))
    ensure(cut>=start,'inconsistent time window')
    closed=[]
    carried=qa=0
    for t in trades:
        end=at(t['exitTime'])
        if end<start:continue
        if history and end>cut:continue
        ensure(end<=cut,'trade closed during snapshot')
        if t['strategy'].startswith('Sandbox QA '):
            qa+=1
            continue
        p=settled(t)
        if p['begin']<start:
            carried+=1
            continue
        closed.append(p)
    book=sorted(closed,key=lambda p:p['begin'])
    if not history:
        for p in held:
            ensure(p['begin']<=cut,'holding changed during snapshot')
            if p['begin']<start:carried+=1
            p['begin']=max(start,p['begin'])
            p['end']=cut
            book.append(p)
    for i,p in enumerate(book,1):
        p['index']=i
        ensure(not any(q['ticker']==p['ticker'] and q['end']>p['begin'] for q in book[:i-1]),'same ticker overlap')
    if history:
        check_reference(book)
    analysis=analyze(book,start,cut,history)
    confirm=check_status(get('execution/status'))
    if not history:
        ensure(confirm==status,'restrictions changed')
        last=get('agent/positions')
        ensure(held==current(portfolio,last,now) and last['orders']==second['orders'] and
               get('analytics/trades')==trades,'new execution during review')
        analysis.update(runtime=status,workingOrders=len(second['orders']),openPositions=len(held))
    if carried and not book:
        analysis['state']='prior_entry_requires_review'
    analysis.update(start=start.isoformat(),cut=cut.isoformat(),control=history,closed=len(closed),qaExcluded=qa,
                    carried=carried,profitAfterFees=str(sum((p['net'] for p in closed),D(0))),
                    fees=str(sum((p['fees'] for p in closed),D(0))),source=SOURCE,
                    validatedOOS=False,executionAuthorized=False)
    return analysis


def check_reference(book):
    ref=json.loads((DATA/'trades.json').read_bytes())
    ensure(len(book)==len(ref['cases'])==20 and ref['source']==SOURCE,'prior week changed')
    for p,x in zip(book,ref['cases'],strict=True):
        ensure(p['exact'] and p['begin']==at(x['opened']) and p['end']==at(x['closed']) and
               all(p[k]==x[k] for k in ('index','ticker','qty','number','exit')) and
               all(p[k]==D(x[k]) for k in ('gross','fees','net')),'different settlement')


def analyze(book,start,cut,history):
    slots=[p for p in book if p['exact'] or not p['closed']]
    if slots:observe(slots,frames(RELEASE,start,cut))
    load=lru_cache(maxsize=24)(lambda symbol,date:candles(ROOT/'ai_strategy_data/raw',symbol,date))
    if history:
        bars=json.loads((DATA/'minutes.json').read_bytes())
        extra=json.loads((DOC/'late.json').read_bytes())
        previous=json.loads((EV/'protection-coverage-2026-12-20/intervals.json').read_bytes())['rows']
        ensure(len(slots)==len(bars)==len(previous),'prior size')
    counts=Counter(dict.fromkeys(FIELDS,0))
    oldcounts=Counter(dict.fromkeys(FIELDS,0))
    rows=[]
    for i,p in enumerate(slots):
        expected=None
        if history:
            frozen={at(t):(D(h),D(c),v) for t,h,c,v in bars[i]}
            old=coverage(p,lambda name,date:frozen,bars[i])
            r=previous[i]
            ensure(all(old['counts'][k]==r[v] for k,v in [('traded','minutes'),('cycles','cycles'),('decision','decision'),
                   ('within','candidateWithin'),('overlap','candidateOverlap')]),'prior intervals')
            oldcounts.update(old['counts'])
            expected=bars[i]+(extra if i==len(bars)-1 else [])
        row=coverage(p,load,expected)
        if history and i==len(bars)-1:
            row['beforeLateBars']={k:old['counts'][k] for k in ('traded','decision','within','overlap','absent','missing')}
        row['exposure']=('settled' if p['closed'] else 'provisional')
        rows.append(row)
        counts.update(row['counts'])
    return dict(state='no_exposure' if not book else 'no_direct_proof',rows=rows,counts=dict(counts),
                originalTradedMinutes=oldcounts['traded'] if history else None,
                excludedMultiEvent=len(book)-len(slots),checkedMinutes=None,evaluatedMinutes=None,
                coveragePercent=None,brokerLinkByID=None)


def serialize(data):
    return (json.dumps(data,ensure_ascii=False,sort_keys=True,indent=2)+'\n').encode()


if __name__=='__main__':
    ensure(sys.argv[1:] in ([],['--week']),'unexpected option')
    sys.stdout.buffer.write(serialize(collect(bool(sys.argv[1:]))))
