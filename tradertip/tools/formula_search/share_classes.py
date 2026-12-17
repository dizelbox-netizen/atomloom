"""Intraday divergence of common and preferred shares. Research only. All times are MSK minutes."""
from fractions import Fraction
from decimal import Decimal as D, ROUND_CEILING, ROUND_FLOOR


PAIRS = tuple((s,s+'P') for s in ('BANE','MTLR','NKNC','RTKM','SBER','SNGS','TATN'))
RULES = ('laggard','confirmed','leader','protected')
TIMES = range(720,991,5)
GAP, MIN_GAIN = Fraction(1,100), Fraction(6,1000)
FLOOR, CONFIRM = Fraction(-5,1000), Fraction(1,1000)
START = D(1_000_000)
BP = D(10000)


def observe(tape,at):
    """Only closes strictly before this boundary contribute to the signal."""
    rows=[tape.get(at-1-lag) for lag in (60,5,0)]
    if any(not row or row[2]<=0 for row in rows):
        return None
    # Equality matters at the inclusive 0.1%, 0.6% and 1 pp boundaries.
    old, prior, now = (Fraction(str(r[1])) for r in rows)
    return now/old-1,now/prior-1


def picks(tapes,pairs):
    """Resolve all ties before looking at execution. Pick at most one pair per rule per day."""
    out={}
    for at in TIMES:
        choices=[]
        for a,b in pairs:
            if a not in tapes or b not in tapes:continue
            x,y=observe(tapes[a],at),observe(tapes[b],at)
            if x is None or y is None:continue
            leader,other,hi,lo=(a,b,x,y) if x[0]>y[0] else (b,a,y,x)
            if hi[0]-lo[0] < GAP or hi[0] < MIN_GAIN or lo[0] < FLOOR:
                continue
            choices.append((-(hi[0]-lo[0]),a,leader,other,lo[1] >= CONFIRM))
        for gap,pair,leader,other,confirmed in sorted(choices):
            out.setdefault('laggard',(at,pair,other,-gap))
            if confirmed:
                out.update(confirmed=(at,pair,other,-gap),leader=(at,pair,leader,-gap),protected=(at,pair,other,-gap))
                return out
    return out


def price(value,side,cost,tick):
    if side not in (-1,1) or cost not in (1,2) or value<=0 or tick<0:
        raise ValueError("invalid order conditions")
    p=D(str(value))*(1+side*cost*D('.0007'))
    if tick:
        p=(p/tick).to_integral_value(rounding=ROUND_CEILING if side==1 else ROUND_FLOOR)*tick
    if p<=0:raise ValueError("invalid tick")
    return p


def trade(tape,pick,protected,delay,cost,term,cash):
    at,pair,ticker,gap=pick
    lot,tick=(int(term['Lot']),D(term['Tick'])) if term else (1,D(0))
    if term and (term.get('Issue') or lot<1 or tick<=0):raise ValueError('unknown TQBR terms')
    if delay not in (2,5):raise ValueError('latency')
    entry=at+delay
    row=tape.get(entry)
    if not row or row[2]<=0:return dict(state='missingEntry')
    fee=D('.0005')*cost
    paid=price(row[0],1,cost,tick)*(1+fee)
    def available(r):
        return int(D(str(r[2]))*D('.05')/lot)*lot if term else 1
    qty=min(available(row),int(min(cash*D('.05'),D(50000))/(lot*paid))*lot) if term else 1
    if not qty:return dict(state='noLot')
    high=D('-Infinity')
    reason='time'
    exit_at=at+60
    if protected:
        for boundary in range(at+5,at+60,5):
            # With a five-minute delay the first close may precede the buy.
            if boundary<=entry:continue
            r=tape.get(boundary-1)
            if not r or r[2]<=0:continue
            mark=price(r[1],-1,cost,tick)*(1-fee)/paid-1
            high=max(high,mark)
            if mark<=D('-.008'):
                exit_at,reason=boundary,'stop'
                break
            if high>=D('.005') and high-mark>=D('.002'):
                exit_at,reason=boundary,'trail'
                break
    left=qty
    credit=D(0)
    gross=D(0)
    sales=[]
    for i in range(exit_at+delay,1120):
        r=tape.get(i)
        if not r or r[2]<=0:continue
        amount=min(available(r),left)
        if amount<=0:continue
        credit+=amount*price(r[0],-1,cost,tick)*(1-fee)
        gross+=amount*D(str(r[0]))
        sales.append((i,amount))
        left-=amount
        if not left:break
    debit=qty*paid
    base=dict(entry=entry,qty=qty,exitSignal=exit_at,reason=reason,remaining=left,
              sales=','.join(f'{at}/{n}' for at,n in sales))
    if left:
        return dict(state='open',**base)
    gross-=qty*D(str(row[0]))
    net=credit-debit
    return dict(state='closed',**base,net=net if term else net*BP/debit,
                gross=gross if term else gross*BP/(qty*D(str(row[0]))),invested=debit if term else None)


def summarize(events,kind):
    closed=[x for x in events if x['state']=='closed']
    scores=[x['net'] for x in closed]
    gross=sum((v['gross'] for v in closed),D(0))
    total=sum(scores,D(0))
    best=sum(sorted((v for v in scores if v>0),reverse=True)[:5],D(0))
    return dict(unit='RUB' if kind=='minute' else 'BP',signals=len(events),closed=len(scores),
                winners=sum(v>0 for v in scores),gross=gross,net=total,withoutFive=total-best,
                missingEntry=sum(x['state']=='missingEntry' for x in events),
                noLot=sum(x['state']=='noLot' for x in events),open=sum(x['state']=='open' for x in events),
                trailing=sum(v['reason']=='trail' for v in closed),stop=sum(v['reason']=='stop' for v in closed))


def simulate(dates,feed,scopes,market,kind, *, observed=None):
    groups={(u,k,c,l):[] for u in scopes for k in RULES for c in (1,2) for l in (2,5)}
    cash=dict.fromkeys(groups,START)
    stalled=set()
    for day in dates:
        tapes=feed(day)
        for scope,pairs in scopes.items():
            selected=picks(tapes,pairs)
            for rule,pick in selected.items():
                signal,pair,sym,gap=pick
                if observed is not None:
                    observed[scope,rule] += 1
                for cost in (1,2):
                    for delay in (2,5):
                        k=(scope,rule,cost,delay)
                        if k in stalled:continue
                        term=market[day][sym] if kind=='minute' else None
                        event=trade(tapes[sym],pick,rule=='protected',delay,cost,term,cash[k])
                        if event['state']=='closed' and term:
                            cash[k]+=event['net']
                        if event['state']=='open':stalled.add(k)
                        groups[k].append(dict(day=day,signal=signal,pair=pair,ticker=sym,spreadBP=round(float(gap*10000),4),**event))
    return groups
