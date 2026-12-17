"""Reconcile Laboratory carry receipts and quantify concentration by realization day."""
from datetime import date,datetime
from decimal import Decimal as D,InvalidOperation


def number(text):
    try:
        if type(text) not in (str,int,D):
            raise ValueError('expected exact monetary data')
        v=D(text)
    except InvalidOperation as e:
        raise ValueError('invalid monetary data') from e
    if not v.is_finite():raise ValueError('non-finite monetary data')
    return v


def day_summary(days,totals,cost,arm='formula'):
    """Marks are point-in-time values, not daily realized income."""
    if not days or cost not in ('base','double-cost-delay') or arm not in ('formula','unconditional'):
        raise ValueError('unsupported trial')
    amounts=[]
    marked=exits=0
    last=None
    for d in days:
        stamp=date.fromisoformat(d['day'])
        if stamp.isoformat()!=d['day'] or last is not None and stamp<=last:raise ValueError('unordered or duplicate date')
        last=stamp
        s=d['scenarios'][cost][arm]
        held=s['state']=='OPEN_POSITION'
        if (s['state'] not in ('COMPLETE','OPEN_POSITION') or type(s['closed'])is not int or s['closed']<0
                or type(s['residualShares'])is not int or s['residualShares']<0
                or held!=(s['residualShares']>0) or held!=('markedNetRub' in s)
                or s.get('netRub')is None or s.get('pausedMark')):
            raise ValueError('incomplete or inconsistent trial day')
        mark=number(s.get('markedNetRub','0'))
        marked+=int(held)
        exits+=s['closed']
        amounts.append((number(s['netRub']),d['day']))
    realized=sum(v for v,_ in amounts)
    if (any(type(totals.get(k,0))is not int for k in ('closed','markedSessions','completeSessions'))
            or exits!=totals['closed'] or marked!=totals.get('markedSessions',0)
            or totals['completeSessions']!=len(days)-marked or number(totals['observedNetRub'])!=realized
            or held!=('withMarksNetRub' in totals) or held and 'annualSimplePct' in totals
            or number(totals.get('withMarksNetRub',realized))!=realized+mark):
        raise ValueError('unreconciled day totals')
    gains=sorted(((v,d)for v,d in amounts if v>0),key=lambda x:(-x[0],x[1]))
    best,when=gains[0] if gains else (D(0),None)
    return dict(realized=realized,net=realized+mark,mark=mark,closed=exits,positiveDays=len(gains),
                best=best,bestDay=when,withoutBest=realized-best,
                withoutFive=realized-sum(v for v,_ in gains[:5]))


def evaluate(receipt,small):
    """Distinct from trade-level removal. Never infer live permission."""
    if (receipt.get('executionAuthorized')is not False or receipt.get('validatedOOS')is not False
            or not isinstance(receipt.get('days'),list)):
        raise ValueError('requires a research-only receipt')
    result={}
    passes=True
    for label,cost in [('normal','base'),('stress','double-cost-delay')]:
        group=receipt['totals'][cost]
        current=day_summary(receipt['days'],group['formula'],cost)
        control=day_summary(receipt['days'],group['unconditional'],cost,'unconditional')
        current['control']=control['net']
        # Open gains cannot qualify a strategy. Open losses are included.
        adjusted=current['withoutFive']+min(D(0),current['mark'])
        current['afterLoss']=adjusted
        passes=passes and current['closed']>=20 and adjusted>0 and current['net']>control['net']
        result[label]=current
    return dict(**result,smallStress=number(small),selected=bool(passes and number(small)>0))


def flat_trades(fills):
    """Single-entry long positions only. Keys are actual fill minutes, not submitted orders."""
    closed={}
    active=None
    previous=None
    ticker=None
    for f in fills:
        moment=datetime.fromisoformat(f['SourceMinute'])
        if (moment.tzinfo is None or moment.second or moment.microsecond
                or moment.isoformat()!=f['SourceMinute'] or previous is not None and moment<=previous
                or type(f['Entry'])is not bool or type(f['Buy'])is not bool
                or not isinstance(f['Ticker'],str) or not f['Ticker'].strip()
                or ticker is not None and f['Ticker']!=ticker):
            raise ValueError('invalid minute, ticker or side')
        previous,ticker=moment,f['Ticker']
        px=number(f['Price'])
        fee=number(f['CommissionRub'])
        n=f['Shares']
        if type(n)is not int or n<1 or px<=0 or fee<0:
            raise ValueError('invalid fill economics')
        if f['Entry']:
            if active or not f['Buy'] or f['SourceMinute']in closed or number(f['RealizedNetRub'])!=0:
                raise ValueError('invalid opening')
            active=dict(symbol=f['Ticker'],minute=f['SourceMinute'],price=px,fee=fee,shares=n,
                        sold=0,sales=0,credit=D(0),net=D(0))
            continue
        if not active or f['Buy'] or active['sold']+n>active['shares']:
            raise ValueError('unbound or unordered closing')
        active['sold']+=n
        active['sales']+=1
        active['credit']+=px*n-fee
        active['net']+=number(f['RealizedNetRub'])
        active['exit']=f['SourceMinute']
        if active['sold']==active['shares']:
            if active['net']!=active['credit']-active['shares']*active['price']-active['fee']:
                raise ValueError('incorrect realized amount')
            closed[active['minute']]=active
            active=None
    return closed,active


def bridge(original,limited):
    """Fixed execution at original per-share P/L first, then changed exits and unmatched trades."""
    left,right=original['closed'],limited['closed']
    shared=sorted(left.keys()&right.keys())
    size=execution=D(0)
    changes=[]
    for minute in shared:
        a,b=left[minute],right[minute]
        if (a['symbol']!=b['symbol'] or a['price']!=b['price']
                or a['fee']*b['shares']!=b['fee']*a['shares']):
            raise ValueError('different instrument, fill price or fee at matched entry')
        rescaled=a['net']*b['shares']/a['shares']
        size+=rescaled-a['net']
        execution+=b['net']-rescaled
        changes.append(dict(minute=minute,price=a['price'],originalQty=a['shares'],limitedQty=b['shares'],
                          originalExit=a['exit'],limitedExit=b['exit'],originalNet=a['net'],limitedNet=b['net'],
                          sizeEffect=rescaled-a['net'],exitEffect=b['net']-rescaled))
    gone=sum((left[k]['net']for k in sorted(left.keys()-right.keys())),D(0))
    new=sum((right[k]['net']for k in sorted(right.keys()-left.keys())),D(0))
    residual=limited['other']-original['other']
    delta=limited['net']-original['net']
    if abs(size+execution+new-gone+residual-delta)>D('0.0000001'):
        raise ValueError('unexplained account difference')
    return dict(before=original['net'],after=limited['net'],delta=delta,matched=len(shared),
                removed=len(left)-len(shared),added=len(right)-len(shared),sizeEffect=size,exitEffect=execution,
                removedEffect=-gone,addedEffect=new,otherEffect=residual),changes
