"""Read-only comparison of sandbox fills with the specific long selection receipt.

Clock checks use decision closes. Partial fills, linked full exits and fees are reconciled.
Result is not a historical reconstruction of account eligibility or live P/L.
"""
import argparse
from collections import Counter
from datetime import datetime, timedelta, timezone
import json
import math
from pathlib import Path
import re

from capture import assignments, read, release_hash
from protocol_study import evidence
from search import ROOT, STATE, pack, sha

MSK=timezone(timedelta(hours=3))
FLAGS=dict(executionAuthorized=False,validatedOOS=False)


def stamp(value):
    if not isinstance(value,str):
        raise ValueError('missing timestamp')
    # Go RFC3339Nano uses a variable fraction. Python 3.9 accepts only 3 or 6 digits.
    m=re.fullmatch(r'(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2})(?:\.(\d{1,9}))?(Z|[+-]\d{2}:\d{2})',value)
    if not m:
        raise ValueError('expected zoned RFC3339 timestamp')
    t=datetime.fromisoformat(m[1]+'.'+(m[2] or '').ljust(6,'0')[:6]+m[3].replace('Z','+00:00'))
    return t.astimezone(MSK)


def money(value, *, positive=False):
    return type(value) in (float,int) and math.isfinite(value) and (value>0 if positive else value>=0)


def same_amount(value,expected):
    return money(value) and math.isclose(value,expected,rel_tol=1e-12,abs_tol=1e-6)


def verified_prefix(history,raw):
    if (history.get('status')!='ready' or history.get('readOnly') is not True
            or any(history.get(k) is not False for k in ('truncated','recoveryBlocked'))
            or history['legacyRecords']!=0 or history['beyondCheckpointBytes']!=0
            or len(history['rows'])!=history['totalRecordedOrders']
            or history['prefixBytes']!=len(raw) or history['prefixSHA256']!=sha(raw)):
        raise ValueError('incomplete or inconsistent execution history')
    if raw and not raw.endswith(b'\n'):
        raise ValueError('incomplete final journal line')
    by_id={r['orderId']:r for r in history['rows']}
    if len(by_id)!=len(history['rows']) or not all(by_id):
        raise ValueError('ambiguous order history')
    totals=Counter()
    notionals=Counter()
    commissions=Counter()
    deltas=Counter()
    for line in raw.splitlines():
        f=json.loads(line)
        o=f['order']
        oid=o['order_id']
        r=by_id.get(oid)
        if (r is None or f['version']!=1 or f['ticker']!=o['ticker'] or f['ticker']!=r['ticker']
                or type(f['buy'])is not bool or f['buy'] is not o['buy'] or f['buy'] is not r['isBuy']
                or type(f['shares'])is not int or f['shares']<=0):
            raise ValueError('unbound fill')
        totals[oid]+=f['shares']
        deltas[oid]+=1
        if (not money(f['price'],positive=True) or not money(f['fee']) or f.get('fee_source')!='broker'
                or r.get('feeConfirmed')is not True or o['requested_shares']!=r['requestedShares']
                or type(o['requested_shares'])is not int or totals[oid]>o['requested_shares']):
            raise ValueError('unverified amount or fill size')
        notionals[oid]+=f['shares']*f['price']
        commissions[oid]+=f['fee']
        if (o['cumulative_shares']!=totals[oid] or not same_amount(o['cumulative_notional'],notionals[oid])
                or not same_amount(o['cumulative_commission'],commissions[oid])):
            raise ValueError('cumulative quantity or amount mismatch')
        yield f
    if set(totals)!=set(by_id) or any(totals[k]!=r['filledShares'] or deltas[k]!=r['recordedDeltas']
                                         or not same_amount(r['notionalRUB'],notionals[k])
                                         or not same_amount(r['reportedCommissionRUB'],commissions[k])
                                         or not same_amount(r['averageFillPrice'],notionals[k]/totals[k])
                                         for k,r in by_id.items()):
        raise ValueError('journal and dashboard disagree')


def link_roundtrips(fills,entries,decisions):
    """Report complete, unambiguous, same-decision exits. Never match FIFO by ticker."""
    exits={}
    last_buy={}
    for f in fills:
        if f['buy']:
            d=(f['order'].get('entryDecision') or {}).get('id')
            if d in entries:last_buy[d]=max(stamp(f['at']),last_buy.get(d,stamp(f['at'])))
            continue
        allocations=f.get('strategyAllocations') or []
        linked={a['entryDecisionID'] for a in allocations if a.get('entryDecisionID') in entries}
        for d in linked:
            rev,n,t=decisions[d][:3]
            if (len(allocations)!=1 or f['ticker']!=t or allocations[0].get('exit') is not True
                    or allocations[0].get('strategyNumber')!=n or allocations[0].get('strategyRevisionID')!=rev
                    or allocations[0].get('shares')!=f['shares']):
                raise ValueError('ambiguous exit allocation')
            exits.setdefault(d,[]).append(f)
    for d,trades in exits.items():
        row=entries[d]
        qty=sum(f['shares'] for f in trades)
        if qty>row['shares'] or min(stamp(f['at']) for f in trades)<last_buy[d]:
            raise ValueError('inconsistent exit quantity or sequence')
        if qty!=row['shares']:continue
        value=sum(f['shares']*f['price'] for f in trades)
        fees=sum(f['fee'] for f in trades)
        row['closed']=dict(lastMSK=max(stamp(f['at']) for f in trades).isoformat(),
            price=round(value/qty,8),fees=round(fees,8),
            netAfterFees=round(value-row['notional']-row['fee']-fees,8))


def compare_fills(history,raw,roster,protocols):
    # First actual fill per decision. A second fill of a partially filled
    # order, or an additional order linked to that decision, is not a new signal.
    active={(s['idea'],s['number'],ticker):s['version'] for s in roster for ticker in s['modes']}
    if len(active)!=sum(len(s['modes']) for s in roster):
        raise ValueError('duplicate active assignment')
    entries={}
    decisions={}
    order_links={}
    skipped=Counter()
    fills=list(verified_prefix(history,raw))
    for f in fills:
        if not f['buy']:continue
        o=f['order']
        d=o.get('entryDecision')or{}
        orig=d.get('strategyOrigin')or{}
        alloc=f.get('strategyAllocations')or[]
        if not orig and not alloc:
            skipped['notLaboratory']+=1
            continue
        if len(alloc)!=1 or not orig:
            raise ValueError('incomplete or ambiguous entry allocation')
        a=alloc[0]
        t=f['ticker']
        n=orig['strategyNumber']
        rev=orig['strategyRevisionID']
        if (not d.get('id') or d.get('buy')is not True or d['ticker']!=t or a.get('exit')is not False
                or a['entryDecisionID']!=d['id'] or a['shares']!=f['shares']
                or (a['strategyNumber'],a['strategyRevisionID'])!=(n,rev)):
            raise ValueError('decision and fill disagree')
        identity=(rev,n,t,d['at'],d['market']['barBegin'],d['market']['intervalMinutes'])
        if (decisions.setdefault(d['id'],identity)!=identity or
                order_links.setdefault(o['order_id'],d['id'])!=d['id']):
            raise ValueError('ambiguous decision link')
        if (rev,n,t) not in active:
            skipped['notCurrentRevision']+=1
            continue
        p=protocols.get((n,t))
        if not p:
            skipped['noSelectedMinuteReceipt']+=1
            continue
        if p['version']!=active[rev,n,t]:
            raise ValueError('strategy version changed')
        market=d['market']
        minutes=market['intervalMinutes']
        if type(minutes)is not int or not 0<minutes<=1440:
            raise ValueError('invalid decision clock')
        cut=stamp(market['barBegin'])+timedelta(minutes=minutes)
        at=stamp(d['at'])
        filled=stamp(f['at'])
        if (not cut<=stamp(market['observedAt'])<=at<=filled or cut.second or cut.microsecond
                or not money(d['referencePrice'],positive=True)):
            raise ValueError('invalid decision sequence')
        minute=cut.hour*60+cut.minute
        row=dict(number=n,ticker=t,closeMSK=cut.isoformat(),decisionMSK=at.isoformat(),
                 firstFillMSK=filled.isoformat(),shares=f['shares'],entryFrom=p['entryFrom'],
                 referencePrice=d['referencePrice'],notional=f['shares']*f['price'],fee=f['fee'],
                 entryUntil=p['entryUntil'],maxEntries=p['maxEntries'],
                 outsideClock=not p['entryFrom']<=minute<=p['entryUntil'],
                 crossDate=filled.date()!=cut.date())
        prior=entries.get(d['id'])
        if prior is not None:
            if any(row[k]!=prior[k] for k in ('number','ticker','decisionMSK','closeMSK','referencePrice')):
                raise ValueError('entry ID reused on a new decision')
            prior['shares']+=f['shares']
            prior['notional']+=row['notional']
            prior['fee']+=f['fee']
            prior['firstFillMSK']=min(prior['firstFillMSK'],row['firstFillMSK'],key=stamp)
            prior['crossDate']=prior['firstFillMSK'][:10]!=prior['closeMSK'][:10]
        else:
            entries[d['id']]=row
    link_roundtrips(fills,entries,decisions)
    counts=Counter()
    previous={}
    rows=sorted(entries.values(),key=lambda x:stamp(x['firstFillMSK']))
    for row in rows:
        key=(row['number'],row['ticker'],row['firstFillMSK'][:10])
        counts[key]+=1
        row['averagePrice']=round(row.pop('notional')/row['shares'],8)
        before=previous.get(key)
        if before and stamp(before['lastMSK'])<stamp(row['firstFillMSK']):
            row['reentry']=dict(afterSeconds=round((stamp(row['firstFillMSK'])-stamp(before['lastMSK'])).total_seconds(),3),
                                aboveExitRub=round(row['averagePrice']-before['price'],8))
        previous[key]=row.get('closed')
        row['entryToday']=counts[key]
        row['beyondCount']=counts[key]>row['maxEntries']
        row['different']=row['outsideClock'] or row['beyondCount'] or row['crossDate']
    return dict(orders=history['totalRecordedOrders'],skippedBuyDeltas=dict(skipped),compared=len(rows),
                differences=sum(r['different']for r in rows),outsideClock=sum(r['outsideClock']for r in rows),
                beyondCount=sum(r['beyondCount']for r in rows),rows=rows)


def settings_info():
    settings=read('settings')
    if (settings.get('environment')!='SANDBOX' or settings.get('formulaTiming')is not True
            or settings['trading']['short']is not False):
        raise ValueError('expected long Sandbox with Laboratory timing')
    return {k:settings[k]for k in ('uncappedEntries','manual','formulaTiming','maxOrderShare')}


def verified_journal(history,folder):
    # Select by exact prefix, never by file order or a user-supplied account ID.
    size=history['prefixBytes']
    if type(size)is not int or not 0<=size<=256*1024**2:
        raise ValueError('missing or unsupported checkpoint size')
    if size==0:
        # A genuinely empty, attested history gives no evidence of behavior.
        if history['prefixSHA256']!=sha(b'') or history['totalRecordedOrders']!=0:
            raise ValueError('inconsistent empty checkpoint')
        return b''
    matches=[]
    for path in folder.glob('[!.]*/engine_state.json.fills.jsonl'):
        if path.parent.name.startswith('.') or path.is_symlink() or path.parent.is_symlink() or not path.is_file():
            continue
        if path.stat().st_size!=size:continue
        raw=path.read_bytes()
        if sha(raw)==history['prefixSHA256']:matches.append(raw)
    if len(matches)!=1:
        raise ValueError('expected exactly one matching sandbox checkpoint')
    return matches[0]


def review(source,folder):
    version=release_hash()
    s=settings_info()
    roster=assignments(read('research/strategy-ideas?action=enabled'))
    protocols,missing=evidence(dict(strategies=roster),source)
    history=read('orders')['recordedHistory']
    result=compare_fills(history,verified_journal(history,folder),roster,protocols)
    end=read('orders')['recordedHistory']
    if (any(end.get(k)!=history[k] for k in ('prefixSHA256','prefixBytes','status','readOnly','truncated',
              'recoveryBlocked','beyondCheckpointBytes','legacyRecords','totalRecordedOrders','rows'))
            or release_hash()!=version
            or settings_info()!=s or assignments(read('research/strategy-ideas?action=enabled'))!=roster):
        raise ValueError('dashboard changed, retry')
    snap=json.loads((STATE/'comparison/roster.json').read_bytes())
    saved=snap['selection']
    captured=[{k:r[k]for k in ('number','idea','version','modes')} for r in saved['strategies']]
    if sha(pack(saved))!=snap['sha256']:
        raise ValueError('frozen roster digest mismatch')
    return dict(environment='SANDBOX',asOf=stamp(history['capturedAt']).isoformat(),release=version,
                recordedRosterAt=snap['asOf'],sameReleaseAsResearch=version==snap['release'],
                sameAssignmentsAsResearch=captured==roster,settings=s,verifiedAssignments=len(protocols),
                comparisonBasis='sandboxFills',liveDashboardChecked=True,
                unmatchedAssignments=Counter(missing.values()),**result,**FLAGS)


if __name__=='__main__':
    parser=argparse.ArgumentParser()
    parser.add_argument('selection',type=Path)
    args=parser.parse_args()
    source=json.loads(args.selection.read_bytes())
    result=review(source,ROOT/'data/sandbox-tests/SFB1/runtime01/data')
    print(json.dumps(result,indent=2,ensure_ascii=False))
