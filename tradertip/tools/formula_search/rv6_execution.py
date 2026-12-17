"""Independent RV6 reconciliation and a one-attempt M1 limit-exit counterfactual."""
from datetime import datetime
from decimal import Decimal as D, ROUND_CEILING, ROUND_FLOOR
import gzip
from hashlib import sha256
from pathlib import Path
from typing import NamedTuple
import re


class Minute(NamedTuple):
    opening: D
    high: D
    low: D
    close: D
    volume: int


def minute(at):
    dt = datetime.fromisoformat(at)
    if dt.utcoffset().total_seconds() != 10800 or dt.second or dt.microsecond:
        raise ValueError('Expected whole Moscow minutes')
    return dt.hour * 60 + dt.minute


def observations(root: Path, date, symbol, pin):
    if not (re.fullmatch(r'\d{4}-\d\d-\d\d', date) and '2025-08-12' <= date <= '2026-12-02'
            and re.fullmatch('[A-Z0-9]+', symbol) and re.fullmatch('[0-9a-f]{64}', pin)):
        raise ValueError('Invalid historical key')
    stamp = date.replace('-', '/')
    pinned = root / 'verified' / stamp / (symbol + '-' + pin + '.txt')
    for path in (pinned, pinned.with_suffix('.txt.gz'), root / stamp / (symbol + '.txt')):
        if not path.is_file():
            continue
        raw = path.read_bytes()
        if path.suffix == '.gz':
            raw = gzip.decompress(raw)
        if sha256(raw).hexdigest() != pin:
            continue
        result = {}
        for line in raw.decode().splitlines():
            cols = line.split('\t')
            stamp = minute(cols[0])
            if cols[0][:10] != date or stamp in result:
                raise ValueError('Unexpected session or repeated minute')
            result[stamp] = Minute(*(D(x) for x in cols[1:5]), int(cols[5]))
        return result
    raise ValueError(('Missing pinned M1', date, symbol))


def quote(price, tick, multiplier, buy):
    delta = D('0.0007') * multiplier * (1 if buy else -1)
    return (price * (1 + delta) / tick).to_integral_value(rounding=ROUND_CEILING if buy else ROUND_FLOOR) * tick


def resting_price(fill, tape, mult):
    """Recreate a 30 bp limit from the last observed close. Touching is insufficient."""
    eligible, actual = minute(fill['EligibleAt']), minute(fill['SourceMinute'])
    tick, buy, lot = fill['Tick'], fill['Buy'], fill['Lot']
    decision = eligible - mult
    if not (eligible <= actual < eligible + 15 and decision % 15 == 0):
        raise ValueError('Outside the registered order window')
    prior = [t for t in tape if 600 <= t < decision and tape[t].volume > 0]
    if not prior:
        raise ValueError('Missing close before the signal')
    reference = tape[max(prior)].close
    factor = D('0.997') if buy else D('1.003')
    rounding = ROUND_FLOOR if buy else ROUND_CEILING
    limit = (reference * factor / tick).to_integral_value(rounding=rounding) * tick
    if D(fill['RestingLimitRub']) != limit:
        raise ValueError(('Signal close or limit', fill['Ticker'], fill['SourceMinute'], reference, limit, fill['RestingLimitRub']))
    for t in range(eligible, actual + 1):
        bar = tape.get(t)
        if bar is None or bar.volume < lot * 20:
            continue
        adjusted = quote(bar.low if buy else bar.high, tick, mult, buy)
        crossed = adjusted < limit if buy else adjusted > limit
        if crossed:
            if t != actual:
                raise ValueError('Skipped an earlier eligible fill')
            return limit
    raise ValueError('No cross beyond the limit')


def accounting(fills, tape, mult):
    if not fills or not fills[0]['Entry'] or len(fills) < 2:
        raise ValueError('Expected a complete trade')
    fee = D('0.0005') * mult
    first = fills[0]
    direction = 1 if first['Buy'] else -1
    entry, lot = D(first['Price']), first['Lot']
    previous = -1
    net = realized = gross = fees = D(0)
    quantity = 0
    for i, row in enumerate(fills):
        point = minute(row['SourceMinute'])
        size = row['Shares']
        buying = row['Buy']
        if not (point > previous and point >= minute(row['EligibleAt'])
                and point + 1 == minute(row['KnownAt']) and row['Entry'] == (i == 0)
                and row['Buy'] == (first['Buy'] if i == 0 else not first['Buy'])
                and row['Ticker'] == first['Ticker'] and row['DataSHA256'] == first['DataSHA256']
                and row['Lot'] == lot and row['Tick'] == first['Tick'] and lot > 0 and size > 0 and size % lot == 0
                and all(row[field][:10] == first['SourceMinute'][:10] for field in ('SourceMinute','EligibleAt','KnownAt'))):
            raise ValueError('Invalid fill order or terms')
        previous = point
        bar = tape[point]
        passive = 'RestingLimitRub' in row
        if passive and not row['Entry']:
            raise ValueError('Unexpected passive exit')
        price = resting_price(row, tape, mult) if passive else quote(bar.opening, row['Tick'], mult, buying)
        commission = price * size * fee
        if not (price == D(row['Price']) and bar.opening == row['CandleOpen']
                and bar.volume == row['MinuteVolume'] and size * 20 <= bar.volume
                and commission == D(row['CommissionRub'])):
            raise ValueError(('Price, volume or commission', row['SourceMinute'], row['Ticker'], price, row['Price']))
        if i == 0:
            if (not passive and point != minute(row['EligibleAt'])) or price * size + commission > 50000:
                raise ValueError('Unexpected entry budget or time')
            quantity = size
            pnl = D(0)
        else:
            quantity -= size
            pnl = ((price - entry) * direction - (price + entry) * fee) * size
        if pnl != D(row['RealizedNetRub']) or quantity < 0:
            raise ValueError('Exit proceeds')
        realized += pnl
        gross += price * size * (-1 if buying else 1)
        fees += commission
        net = gross - fees
    if quantity or net != realized:
        raise ValueError('Residual position or inconsistent cash')
    return dict(net=net, gross=gross, fees=fees, openingValue=entry*first['Shares'])


def lock_state(entry, high, close, tick, net_return, arm):
    if entry <= 0 or close <= 0 or high < close or tick <= 0 or arm <= 0:
        return 'unavailable'
    if high < entry * (1 + arm) - tick * D('1e-8'):
        return 'waiting'
    if high - close < tick * D('0.99999999'):
        return 'armed'
    if net_return < D('0.001'):
        return 'below_floor'
    return 'triggered'


def attempt(fills, tape, mult, arm, observe=None):
    """Consider only complete post-fill minutes strictly before the usual exit decision."""
    first = fills[0]
    if not first['Buy'] or not first['Entry']:
        raise ValueError('Expected a long entry')
    fee = D('0.0005') * mult
    entry = D(first['Price'])
    tick, lot = first['Tick'], first['Lot']
    high = D(0)
    decision = minute(fills[1]['EligibleAt']) - mult
    missed_floor = False
    answer = dict(trigger=-1, offerMinute=-1, sold=0, limit=D(0), belowFloor=False,
                  outcome='no_trigger', change=D(0))
    for m in range(minute(first['KnownAt']), decision - 1):
        bar = tape.get(m)
        if not bar or not bar.volume:
            continue
        high = max(high, bar.high)
        limit = quote(bar.close, tick, mult, False)
        net_return = (limit - entry - (limit + entry) * fee) / entry
        status = lock_state(entry, high, bar.close, tick, net_return, arm)
        if observe is not None:
            observe(entry, high, bar.close, tick, net_return, arm, status)
        if status == 'below_floor':
            missed_floor = True
        if status != 'triggered':
            continue
        eligible = m + 1 + mult
        answer.update(trigger=m + 1, offerMinute=eligible, limit=limit)
        if eligible >= decision:
            answer.update(outcome='formula_priority')
            break
        future = tape.get(eligible)
        if not future or not future.volume or quote(future.opening, tick, mult, False) <= limit:
            answer.update(outcome='no_price')
            break
        sold = min(first['Shares'], (future.volume // (20 * lot)) * lot)
        if not sold:
            answer.update(outcome='no_lot')
            break
        remaining = first['Shares'] - sold
        proceeds = limit * sold
        unmodified = D(0)
        for row in fills[1:]:
            size = min(row['Shares'], remaining)
            proceeds += D(row['Price']) * size
            remaining -= size
            unmodified += D(row['Price']) * row['Shares']
        if remaining:
            raise ValueError('Missing residual sale')
        answer.update(outcome='full' if sold == first['Shares'] else 'partial',
                      sold=sold, change=(proceeds - unmodified) * (1 - fee))
        break
    answer.update(belowFloor=missed_floor)
    return answer

