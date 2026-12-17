"""Independent ledger for offline D1 partitions. All execution timestamps use Moscow time."""
from collections import defaultdict
from datetime import timedelta
from decimal import Decimal as D, ROUND_CEILING, ROUND_FLOOR, localcontext
from capacity import check, stamp


def same(x, y, what):
    # The replay stores weighted entry cost per share at 28 decimal places.
    check(abs(D(x) - D(y)) < D('0.00000001'), what)


def check_fill(f, day, mode, lag, width, previous, tick_data):
    buy = f['Entry']
    check(buy is f['Buy'] and f['Scenario']==mode and f['Arm']=='formula', 'wrong fill side or scenario')
    t, eligible = stamp(f['SourceMinute']), stamp(f['EligibleAt'])
    check(t.date().isoformat()==day and t>=eligible and (previous is None or t>previous) and
          t+timedelta(minutes=1)==stamp(f['KnownAt']), 'invalid execution time')
    offset = (t-eligible)//timedelta(minutes=1)
    mult = 1 if mode=='base' else 2
    if buy:
        check(eligible==t.replace(hour=10, minute=5)+timedelta(minutes=lag or mult)
              and 0<=offset<width, 'outside buy interval')
    qty, lot = f['Shares'], f['Lot']
    check(type(qty) is int and type(lot) is int and lot>0 and qty>0 and qty%lot==0, 'invalid lot')
    opening, volume = tick_data(day, f['Ticker'], f['DataSHA256'], t)
    check(opening==D(str(f['CandleOpen'])) and volume==f['MinuteVolume'] and
          qty<=volume*D('.05'), 'raw minute or participation mismatch')
    tick = D(str(f['Tick']))
    factor = 1 + D('.0007')*mult*(1 if buy else -1)
    price = (opening*factor/tick).to_integral_value(rounding=ROUND_CEILING if buy else ROUND_FLOOR)*tick
    fee = price * qty * D('.0005')*mult
    check(price>0 and price==D(f['Price']) and fee==D(f['CommissionRub']), 'price or fee mismatch')
    return t, offset+1, price*qty, fee


def audit(rows, calendar, lag, tick_data, order_limit=None, *, intraday_exits=False):
    with localcontext() as ctx:
        ctx.prec = 52
        return _audit(rows, calendar, lag, tick_data, order_limit, intraday_exits)


def _audit(rows, calendar, lag, tick_data, order_limit, intraday_exits):
    slots, width, mode = (rows[0][k] for k in ['Slots','Minutes','Scenario'])
    check(slots in (1,2,4,5) and width in (1,5) and mode in ('base','double-cost-delay'), 'unknown portfolio')
    check(calendar and calendar==sorted(set(calendar)) and
          [(r['Day'],r['Slot']) for r in rows]==[(day,i) for day in calendar for i in range(slots)], 'incorrect session roster')
    initial = D(1000000)
    part = initial/slots
    held, trades, series = {}, [], []
    cash = [part]*slots
    pending = [D(0)]*slots
    earnings = [D(0)]*slots
    fills = orders = bought = peak_positions = 0
    fees = spent = dividends = worst = D(0)
    ceiling = part if order_limit is None else D(order_limit)
    check(0 < ceiling <= part, "invalid partition limit")
    peak = initial
    for j,day in enumerate(calendar):
        locked = {t['ticker'] for t in held.values()}
        check(len(locked)==len(held), 'duplicate open ticker')
        marked = D(0)
        for r in rows[j*slots:(j+1)*slots]:
            i = r['Slot']
            check((slots,width,mode)==(r['Slots'],r['Minutes'],r['Scenario']), 'mixed scenarios')
            score = r['Score']
            chosen = r['Chosen']
            cap = D(r['Limit'])
            was_held = i in held
            early_sale = D(0)
            if chosen:
                if was_held and intraday_exits:
                    # A new D1 decision is possible only after a confirmed sale of
                    # the entire prior holding by 10:05. Reserve its ticker all day.
                    old = held[i]
                    remaining = old['remaining']
                    for f in r['Fills'] or []:
                        if f['Entry'] or not remaining:
                            break
                        at = stamp(f['KnownAt'])
                        check(at <= at.replace(hour=10, minute=5) and f['Ticker']==old['ticker'], 'unconfirmed turnover')
                        remaining -= f['Shares']
                        early_sale += D(f['Price'])*f['Shares']-D(f['CommissionRub'])
                    check(remaining==0 and early_sale>0, 'unconfirmed turnover')
                check((not was_held or early_sale>0) and chosen not in locked, 'ticker already reserved')
                locked.add(chosen)
                orders+=1
            else:
                check(cap==0, 'unassigned budget')
            income = D(score.get('dividendNetRub','0'))
            check(not income or was_held, 'unowned dividend')
            dividends+=income
            pending[i]+=income
            realized = outflow = flow = D(0)
            previous = None
            entries = closed = 0
            for f in r['Fills'] or []:
                previous, step, value, fee = check_fill(f,day,mode,lag,width,previous,tick_data)
                fills+=1
                fees+=fee
                ticker = f['Ticker']
                qty = f['Shares']
                if f['Entry']:
                    check(closed==int(was_held) and chosen==ticker and D(f['RealizedNetRub'])==0, 'unassigned buy')
                    if i not in held:
                        held[i] = dict(slot=i+1,ticker=ticker,entry=day,exit=None,shares=0,remaining=0,
                                       debitRub=D(0),netRub=D(0),buys=0,sales=0)
                        entries+=1
                        bought+=1
                    trade = held[i]
                    outflow+=value+fee
                    spent+=value+fee
                    check(outflow<=cap*step/width, 'premature or excessive purchase')
                    trade['shares']+=qty
                    trade['remaining']+=qty
                    trade['buys']+=1
                    trade['debitRub']+=value+fee
                    flow-=value+fee
                else:
                    check((was_held or intraday_exits and entries==1) and i in held and held[i]['ticker']==ticker and
                          held[i]['remaining']>=qty, 'unmatched sale')
                    trade=held[i]
                    gain = value-fee-trade['debitRub']*qty/trade['shares']
                    same(gain,f['RealizedNetRub'],'exit gain')
                    trade['netRub']+=gain
                    trade['sales']+=1
                    trade['remaining']-=qty
                    realized+=gain
                    flow+=value-fee
                    if trade['remaining']==0:
                        trade['exit']=day
                        trades.append(held.pop(i))
                        closed+=1
            settlement = D(r['Cash'])-cash[i]-flow
            check(0<=settlement<=pending[i], 'unexplained cash transfer')
            if chosen:
                same(cap,min(ceiling,cash[i]+settlement+early_sale)*D('.125'),'partition budget')
            pending[i]-=settlement
            cash[i]+=flow+settlement
            check(cash[i]>=0 and (entries,closed)==(score['entries'],score['closed']), 'entries or cash')
            same(realized+income,score['netRub'],'daily net')
            earnings[i]+=realized+income
            same(part+earnings[i],r['Balance'],'realized equity')
            residual = D(0)
            if i in held:
                h=held[i]
                check(score['state']=='OPEN_POSITION' and score['residualShares']==h['remaining'] and
                      score['residualTicker']==h['ticker'] and 'markedNetRub' in score,'unmarked remainder')
                residual=h['debitRub']*h['remaining']/h['shares']
                marked+=D(score['markedNetRub'])
            else:
                check(score['state']=='COMPLETE' and score['residualShares']==0 and
                      not D(score.get('markedNetRub',0)), 'phantom position')
            same(cash[i]+pending[i]+residual,r['Balance'],'cash/inventory reconciliation')
        peak_positions=max(peak_positions,len(held))
        net=sum(earnings)+marked
        series.append([day,net,len(held)])
        peak=max(peak,initial+net)
        worst=min(worst,100*((initial+net)/peak-1))
    closed_net=sum((z['netRub'] for z in trades),D(0))
    partial=sum((z['netRub'] for z in held.values()),D(0))
    same(net,closed_net+partial+dividends+marked,'final equity')
    wins=sorted((t for t in trades if t['netRub']>0),key=lambda t:-t['netRub'])
    return dict(slots=slots,minutes=width,mode=mode,lag=lag,entries=bought,attempts=orders,fills=fills,spent=spent,
                fees=fees,closed=len(trades),winners=len(wins),closedRub=closed_net,partialRub=partial,
                dividends=dividends,marked=marked,net=net,drawdown=worst,peakPositions=peak_positions,
                largest=wins[0]['netRub'] if wins else D(0),bestTicker=wins[0]['ticker'] if wins else None,
                withoutFive=closed_net-sum(t['netRub'] for t in wins[:5]),trades=trades,open=list(held.values()),series=series)
