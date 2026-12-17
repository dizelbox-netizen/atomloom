"""Single-pass historical replay of the four frozen RV6 formulas.

No network, live account, trading decisions or mutable engine state. Results
must pass the cross-check against r801 before application to earlier years.
"""
from dataclasses import dataclass
from decimal import Decimal as D, ROUND_FLOOR, ROUND_CEILING
from statistics import median
from datetime import date

from tools.formula_search.rv6_execution import Minute, quote

CAP = D(50000)
CODES = ('01','02','03','04')


@dataclass(frozen=True)
class Offer:
    symbol: str
    at: int
    side: int
    weight: float
    close: D
    lot: int
    tick: D


def decisions(symbol, session, history, lot, tick, signal):
    """Only the observed prefix is passed to each signal and ranking function."""
    for i, bar in enumerate(session):
        if not 630 <= bar.at <= 900 or (i+len(history)<34) or not bar.volume:
            continue
        prefix = (history+session[:i+1])[-36:]
        # A pulse on this bar or on its immediate predecessor is necessary.
        for idx,codes in ((-1,('01',)),(-2,('02','03','04'))):
            event = prefix[idx]
            if event.spread() < .006 or not event.volume:
                continue
            earlier = prefix[idx-34:idx]
            if len(earlier) != 34:
                continue
            base = median(p.volume for p in earlier)
            if base <= 0 or event.volume < 2*base:
                continue
            normal = max(median(p.spread() for p in earlier), .001)
            if event.spread() < 1.8*normal:
                continue
            strength = min(1., .1+.04*min(10.,event.volume/base)+.07*min(event.spread()/normal,6.))
            for code in codes:
                side = signal(prefix, code)
                if side:
                    yield code, Offer(symbol,bar.at,side,strength,D(str(bar.close)),lot,tick)


def passive_limit(offer):
    ratio, rounding = ((D('.997'), ROUND_FLOOR) if offer.side==1 else (D('1.003'),ROUND_CEILING))
    return (offer.close*ratio/offer.tick).to_integral_value(rounding=rounding)*offer.tick


def quantity(price, fee, lot, volume=None):
    units = int(CAP // (price*(1+fee)*lot))
    if volume is not None:
        units = min(units,volume//(20*lot))
    return units*lot


def select(entries, tapes, mult, both, passive):
    """Choose by score and roster order. Never rank by later fillability."""
    fee = D('.0005')*mult
    next_decision = 0
    for at, signals in sorted(entries.items()):
        if at < next_decision:
            continue
        for offer in sorted(signals,key=lambda x:-x.weight):
            buy = offer.side==1
            if not buy and not both:
                continue
            reference = passive_limit(offer) if passive else quote(offer.close,offer.tick,mult,buy)
            if reference<=0 or not quantity(reference,fee,offer.lot):
                continue
            eligible = at + mult
            until = eligible + (15 if passive else 1)
            tape = tapes[offer.symbol]
            for t in range(eligible,until):
                bar = tape.get(t)
                if not bar or bar.volume < 20*offer.lot:
                    continue
                if passive:
                    adverse = quote(bar.low if buy else bar.high,offer.tick,mult,buy)
                    if (buy and adverse>=reference) or (not buy and adverse<=reference):
                        continue
                    price = reference
                else:
                    price = quote(bar.opening,offer.tick,mult,buy)
                qty = quantity(price,fee,offer.lot,bar.volume)
                if qty>0:
                    return offer, t, price, qty
                break
            # The engine clears an expired limit at the end of the first
            # minute whose opening time is outside its execution interval.
            next_decision = until+1 if passive else until
            break
    return None


def roundtrip(entries,tapes,mult,both,passive):
    match = select(entries,tapes,mult,both,passive)
    if match is None:
        return None
    offer, start, price, qty = match
    tape=tapes[offer.symbol]
    fee=D('.0005')*mult
    remaining=qty
    exits=[]
    net=gross=paid_fees=D(0)
    eligible=None
    last=tape[start].close
    for m in range(start+1,1120):
        bar=tape.get(m)
        if bar and bar.volume:
            last=bar.close
        if eligible is not None:
            if m >= eligible and bar:
                q=min(remaining,bar.volume//(20*offer.lot)*offer.lot)
                if q:
                    traded=quote(bar.opening,offer.tick,mult,offer.side<0)
                    change=(traded-price)*offer.side*q
                    costs=(traded+price)*fee*q
                    net += change-costs
                    gross += change
                    paid_fees += costs
                    exits.append((m,traded,q))
                    remaining-=q
                    if not remaining:
                        break
            continue
        close=m+1
        if close%15:
            continue
        mark=quote(last,offer.tick,mult,offer.side<0)
        ret=((mark-price)*offer.side-(mark+price)*fee)/price
        if ret<=D('-.009') or ret>=D('.024') or close-(start+1)>=180 or close>=1080:
            eligible=close+mult
    return dict(symbol=offer.symbol,signal=offer.at,side=offer.side,entry=start,price=price,qty=qty,
                tick=offer.tick,lot=offer.lot,exitAt=eligible,exits=exits,residual=remaining,
                gross=gross,fees=paid_fees,net=net if remaining==0 else None)


def read_legacy(day, data):
    """Validate original bar identity, chronology and share counts without rounding."""
    if not '2016-10-10' <= day <= '2025-12-11' or not data:
        raise ValueError('invalid_input')
    prefix = day+'T'
    tape = {}
    prev = -1
    for line in data.decode('utf-8').splitlines():
        cols = line.split('\t', 6)
        stamp = cols[0]
        if len(cols)<6 or not stamp.startswith(prefix) or stamp[16:]!=':00+03:00' or stamp[13]!=':':
            raise ValueError('invalid_date')
        h,m = int(stamp[11:13]),int(stamp[14:16])
        at = h*60+m
        if not (0<=h<24 and 0<=m<60 and at>prev):
            raise ValueError('invalid_sequence')
        prev=at
        o,hi,lo,c,v=map(D,cols[1:6])
        if not (0<lo<=o<=hi and lo<=c<=hi and hi.is_finite()):
            raise ValueError('invalid_prices')
        if v<0 or not v.is_finite() or int(v)!=v:
            raise ValueError('invalid_volume')
        if 600<=at<1120:
            tape[at]=Minute(o,hi,lo,c,int(v))
    return tape


def reset_reason(first, past):
    """Do not bridge prolonged suspensions or abrupt changes of price scale."""
    if not past:
        return ''
    if not .5 < first.open/past[-1].close < 2:
        return 'scale'
    gap=(date.fromisoformat(first.day)-date.fromisoformat(past[-1].day)).days
    return 'gap' if gap>14 else ''


def finish_pending(position, tape, mult):
    """Carry yesterday's already-triggered exit. No new entry until the last fill."""
    if not position['residual'] or position['exitAt'] is None:
        raise ValueError('No pending exit to carry')
    result=dict(position)
    filled=[]
    side,lot = result['side'],result['lot']
    for m in range(600,1120):
        bar=tape.get(m)
        if not bar:
            continue
        q=min(result['residual'],bar.volume//(20*lot)*lot)
        if not q:
            continue
        px=quote(bar.opening,result['tick'],mult,side<0)
        result['gross']+=(px-result['price'])*q*side
        result['fees']+=(px+result['price'])*q*D('.0005')*mult
        result['residual']-=q
        filled.append((m,px,q))
        if not result['residual']:
            result['net']=result['gross']-result['fees']
            break
    return result, filled

