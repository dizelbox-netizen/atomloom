"""Independent, long-only cash ledger for a variable number of fills and trades per day."""
from decimal import Decimal as D
from statistics import median
from datetime import date

def ensure(condition, message):
    if not condition:
        raise ValueError(message)

def cash_replay(days, scores, fills, policy, stressed, *, splits=None):
    """Daily net has already had its separately checked dividend amount removed."""
    ensure(len(days)==len(scores)==len(fills)>0 and days==sorted(set(days)), 'calendar')
    start,end,limit=(policy[k] for k in ('SessionFrom','SessionUntil','MaxEntries'))
    ensure(all(date.fromisoformat(v).isoformat()==v for v in days), 'calendar')
    first,last_signal=policy['EntryFrom'],policy['EntryUntil']
    lag=policy.get('entryDelayMinutes') or (2 if stressed else 1)
    ensure(all(type(v) is int for v in (first,last_signal,start,end,limit,lag)) and
           start<first<=last_signal<end and lag>=1 and last_signal+lag<end and
           not policy.get('restingEntry') and not policy.get('RestingEntry'), 'market order timing')
    cap=D(str(policy['OrderRub']))
    fee=D(str(policy['CommissionBP']))*(2 if stressed else 1)/10000
    ensure(0<=start<end<=1440 and 0<limit<=100 and cap.is_finite() and fee.is_finite() and 0<fee<1 and cap>0 and
           not policy.get('allowShort') and not policy.get('AllowShort'), 'policy')
    splits=splits or {}
    ensure(all(day in days and type(n)is int and n>1 for day,n in splits.items()), 'split')
    held=closed=wins=overnight=repeats=parts=0
    fees=net=realized=profit=paid=D(0)
    for day,result,orders in zip(days,scores,fills,strict=True):
        if held and day in splits:
            # Adjust only the remaining units. Prior sales and the original cost are unchanged.
            factor=splits[day]
            previous=buy*held
            held*=factor
            buy/=factor
            ensure(buy*held==previous, 'inexact split conversion')
        last=start-1
        entered=exited=0
        current=D(0)
        ensure(result['state']in ('COMPLETE','OPEN_POSITION') and not D(result.get('dividendNetRub','0')), 'unreconciled day')
        for trade in orders or ():
            n,minute=trade['shares'],trade['minute']
            price=D(str(trade['price']))
            ensure(type(n)is int and n>0 and type(minute)is int and last<minute<end and
                   type(trade['confirmedMinute'])is int and trade['confirmedMinute']==minute+1 and type(trade['buy'])is bool and
                   not trade.get('short') and price.is_finite() and price>0, 'fill')
            last=minute
            fees+=fee*price*n
            if trade['buy']:
                ensure(not held and entered<limit and price*n<=cap and first+lag<=minute<=last_signal+lag, 'entry')
                repeats+=int(entered>0)
                held=n;entry_paid=n*price;opening=day;buy=price;entered+=1;profit=D(0)
            else:
                ensure(held>=n,'sell quantity')
                delta=((price-buy)-fee*(price+buy))*n
                current+=delta;profit+=delta;held-=n;parts+=1
                if not held:
                    closed+=1;exited+=1;wins+=int(profit>0);overnight+=int(opening!=day)
                    paid+=entry_paid;realized+=profit
        ensure(result['entries']==entered and result['closed']==exited and result['residualShares']==held and
               (result['state']=='OPEN_POSITION')==bool(held) and D(result['netRub'])==current, 'cash or shares '+day)
        net+=current
    ensure(realized+(profit if held else 0)==net, 'sale proceeds')
    return dict(realized=realized,partial=net-realized,paid=paid,fees=fees,wins=wins,overnight=overnight,
                open=held,closed=closed,additional=repeats,sales=parts)

def preselect(rows):
    """Keep the decision independent of all data in the second period."""
    ensure(len(rows)==2 and {r['cost']for r in rows}=={'base','double-cost-delay'} and
           all(r['mode']=='reference' for r in rows) and len({(r['number'],r['ticker'],r['mid'])for r in rows})==1,'training scope')
    return all(r['firstClosed']>=10 and r['first']>0 for r in rows)

def distribution(values):
    a=list(values)
    return dict(count=len(a),positive=sum(v>0 for v in a),negative=sum(v<0 for v in a),
                median=median(a) if a else None)
