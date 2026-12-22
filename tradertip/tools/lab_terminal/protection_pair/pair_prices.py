"""Independent M1 execution checks. No simulator inputs from later trades."""
from datetime import datetime as DT, timedelta, timezone
from decimal import Decimal as D, ROUND_FLOOR

MSK=timezone(timedelta(hours=3))
MIN=timedelta(minutes=1)
ZERO=D(0)


def check(ok,why):
    if not ok:
        raise ValueError(why)


def stamp(epoch):
    return DT.fromtimestamp(epoch,MSK)


def local(day,clock):
    return DT.fromisoformat(day+'T'+clock+':00+03:00')


class Market:
    def __init__(self,days,delay,cost,tape,terms):
        check(delay in (2,5) and cost in ('base','double-cost-delay'),'scenario')
        self.days=days
        self.lag=delay*MIN
        self.mult=1 if cost=='base' else 2
        self.fee=D('.0005')*self.mult
        self.tape=tape
        self.terms=terms

    def price(self,raw,tick):
        adverse=D(str(raw))*(1-D('.0007')*self.mult)
        return (adverse/tick).to_integral_value(rounding=ROUND_FLOOR)*tick

    def quote(self,s,t):
        day=str(t.date())
        check(day in self.days and local(day,'10:00')<=t<local(day,'18:40') and not t.second and not t.microsecond,'session')
        meta=self.terms[day][s]
        lot,tick=meta['Lot'],D(meta['Tick'])
        check(not meta['Issue'] and lot>0 and tick>0,'terms')
        bar=self.tape(s,day).get(t.isoformat())
        if not bar or not bar[4]:
            return 0,0,ZERO
        volume=int(bar[4])
        check(volume>0 and volume==bar[4] and bar[0]>0,'invalid M1')
        return volume,volume//(20*lot)*lot,self.price(bar[0],tick)

    def attempt(self,s,opened,q,signal):
        t=DT.fromisoformat(signal['signal'])
        due=t+self.lag
        check(t>opened and t.date()==due.date() and signal['ticker']==s and
              signal['opened']==opened.isoformat(),'signal alignment')
        vol,cap,unit=self.quote(s,due)
        limit=D(signal['limit'])
        check(limit>0,'limit')
        if not vol:
            reason='no_print'
        elif unit<limit:
            reason='both' if cap<q else 'price'
        else:
            reason='volume' if cap<q else 'filled'
        known=(due+MIN).isoformat()
        check((signal['result'],signal['cause'],signal['known'])==
              (('filled','',known) if reason=='filled' else ('expired',reason,'')),'wrong resolution')
        return dict(signal=t.isoformat(),source=due.isoformat(),resolved=known,limit=limit,
                    volume=vol,offered=cap,price=unit,reason=reason,kind=signal['kind'])

    def settle(self,s,q,entry,t,fee):
        _,cap,unit=self.quote(s,t)
        qty=min(cap,q)
        if not qty:
            return None
        commission=unit*qty*fee
        net=qty*(unit-entry)-commission-entry*qty*fee
        return (int((t+MIN).timestamp()),qty,unit,commission,net)

    def residual(self,s,q,entry):
        day=self.days[-1]
        close=local(day,'18:39').isoformat()
        tape=self.tape(s,day)
        valid=[t for t,b in tape.items() if t<=close and t>=local(day,'10:00').isoformat() and b[4]>0]
        check(bool(valid),'missing closing quote')
        unit=self.price(tape[max(valid)][3],D(self.terms[day][s]['Tick']))
        return unit,q*(unit*(1-self.fee)-entry*(1+self.fee))

    def position(self,row):
        s=row['Symbol']
        entry,q=D(row['Entry']),row['Shares']
        opened=stamp(row['Opened'])
        check(q>0 and entry>0 and row['Checks']>=0 and D(row['Dividends'])==0,'basis, checks or accrual')
        sales=[]
        if row['Decision']:
            signal=stamp(row['Decision'])
            check(opened<=signal and str(signal.date()) in self.days and row['Checks']>0 and
                  local(str(signal.date()),'10:00')<signal<=local(str(signal.date()),'18:40'),'exit before purchase or invalid time')
            due=signal+self.lag
            for day in self.days:
                if day<str(due.date()):
                    continue
                t=max(due,local(day,'10:00'))
                end=local(day,'18:40')
                while t<end and q:
                    sale=self.settle(s,q,entry,t,self.fee)
                    if sale:
                        sales.append(sale)
                        q-=sale[1]
                    t+=MIN
                if not q:
                    break
        raw=[(v['Known'],v['Qty'],D(v['Price']),D(v['Commission']),D(v['Net'])) for v in row['Sales'] or []]
        check(raw==sales and q==row['Left'],'incorrect prices, order or size')
        mark=ZERO
        if q:
            unit,mark=self.residual(s,q,entry)
            check(unit==D(row['Mark']) and row['MarkDay']==self.days[-1],'valuation')
        return sales,mark,sum((x[4] for x in sales),mark)
