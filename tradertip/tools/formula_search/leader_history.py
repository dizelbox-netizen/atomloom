"""Independent long-only M15 model. Observations stay in memory for one session."""
from collections import Counter
from dataclasses import dataclass, field
from datetime import date
from decimal import Decimal as D
from tools.formula_search.rv6_execution import quote

ZERO = D(0)
LIMIT = D(50000)
METHODS = ('day', 'carry', 'positive', 'protected')


@dataclass(frozen=True)
class Board:
    lot: int
    tick: D
    scale: D = D(1)


@dataclass
class Tape:
    symbol: str
    rows: dict
    board: Board
    bars: dict = field(default_factory=dict, init=False)

    def __post_init__(self):
        last = None
        for at in range(615, 1111, 15):
            live = [self.rows[m] for m in range(at-15, at) if m in self.rows and self.rows[m].volume]
            if live:
                last = live[-1].close
                self.bars[at] = (live[0].opening, max(x.high for x in live),
                                 min(x.low for x in live), last, True)
            elif last is not None:
                self.bars[at] = (last, last, last, last, False)

    def leader(self):
        # Exactly 18 closed bars. No closing or fill-minute observation after 14:30.
        prefix = [self.bars.get(m) for m in range(615, 871, 15)]
        if not all(b and b[4] for b in prefix):
            return None
        opening = prefix[0][0]
        floor, ceiling = min(b[2] for b in prefix), max(b[1] for b in prefix)
        close = prefix[-1][3]
        if (close <= prefix[-1][0] or close < opening * D('1.005')
                or close < floor + D('.75') * (ceiling - floor)):
            return None
        return close / opening - 1

    def price(self, raw, factor, buy):
        if self.board.tick:
            return quote(raw*self.board.scale, self.board.tick, factor, buy)
        return raw * (1 + (1 if buy else -1)*D('.0007')*factor)

    def capacity(self, row):
        if not self.board.tick:
            return int(row.volume > 0)
        lot = self.board.lot
        return row.volume // (20*lot) * lot

    def size(self, price, rate):
        if not self.board.tick:
            return 1
        lot = self.board.lot
        return int(LIMIT // (price * (1+rate) * lot)) * lot


def pick(panel, factor):
    fee = D('.0005') * factor
    chosen, best = None, ZERO
    for tape in panel.values():
        score = tape.leader()
        if score is None or score <= best:
            continue
        if tape.size(tape.price(tape.bars[870][3],factor,True),fee):
            chosen, best = tape, score
    return chosen


def exit_reason(method, overnight, at, mark, peak):
    if method not in METHODS:
        raise ValueError('unknown exit')
    if mark <= D('-.015'):
        return 'stop'
    if peak >= D('.02') and mark <= peak - D('.006'):
        return 'trail'
    if method == 'day':
        return 'deadline' if at >= 1065 else None
    if overnight:
        return 'deadline' if at >= 840 else None
    if (method == 'positive' and at == 1065 or method == 'protected' and at >= 1065) and mark <= 0:
        return 'no_profit'
    if method == 'protected' and at >= 1065 and mark <= peak - D('.004'):
        return 'giveback'
    return None


class Account:
    decision_minute = 870

    def __init__(self, period, method, lag, factor, dated):
        self.key = dict(period=period,method=method,lag=lag,cost=factor)
        self.method, self.lag, self.factor, self.dated = method, lag, factor, dated
        self.fee = D('.0005') * factor
        self.qty = 0
        self.trades = []
        self.fills = []
        self.stats = Counter()
        self.pending = None

    def enter(self, day, chosen):
        at = self.decision_minute+self.lag
        row = chosen.rows.get(at)
        if not row or not row.volume:
            self.stats['entryMinuteAbsent'] += 1
            return
        price = chosen.price(row.opening,self.factor,True)
        size = min(chosen.size(price,self.fee), chosen.capacity(row))
        if size == 0:
            self.stats['noLot'] += 1
            return
        self.entry, self.symbol, self.qty, self.size = day,chosen.symbol,size,size
        self.scale = chosen.board.scale
        self.opening = price
        self.spent = price*size
        self.expenses = self.spent*self.fee
        self.proceeds = ZERO
        self.peak = D('-Infinity')
        self.parts = 0
        self.fills.append((day,at,self.symbol,True,price,size,price*size*self.fee))
        self.stats['entries'] += 1
        if self.dated and self.spent+self.expenses>LIMIT:
            raise ValueError('entry above limit')

    def sell(self, day, tape, lower, upper):
        for m in range(lower,upper):
            row = tape.rows.get(m)
            if not row or not row.volume:
                continue
            size = min(self.qty,tape.capacity(row))
            if not size:
                continue
            price = tape.price(row.opening,self.factor,False)
            self.proceeds += price*size
            self.expenses += price*size*self.fee
            self.fills.append((day,m,self.symbol,False,price,size,price*size*self.fee))
            self.qty -= size
            self.parts += 1
            if self.qty:
                continue
            net = self.proceeds-self.spent-self.expenses
            self.trades.append(dict(self.key,ticker=self.symbol,entry=self.entry,exit=day,exitMinute=m,
                decisionDay=self.pending[0],decisionMinute=self.pending[1],reason=self.pending[2],parts=self.parts,
                days=(date.fromisoformat(day)-date.fromisoformat(self.entry)).days,
                shares=self.size if self.dated else '',buyRub=self.spent if self.dated else '',
                feesRub=self.expenses if self.dated else '',netRub=net if self.dated else '',
                returnBP=net*10000/self.spent))
            self.pending=None
            return m+1
        return upper+1

    def advance(self, day, tape, lower, upper):
        if tape is None:
            self.stats['heldMissing'] += 1
            return
        if self.scale != tape.board.scale:
            ratio = self.scale / tape.board.scale
            if ratio!=int(ratio) or ratio<1:
                raise ValueError('unsupported split')
            self.qty *= int(ratio)
            self.opening /= ratio
            self.scale = tape.board.scale
            self.stats['split'] += 1
        if self.pending:
            self.sell(day,tape,lower,upper)
            return
        for at,b in tape.bars.items():
            if at<=lower or at>upper:
                continue
            price = tape.price(b[3],self.factor,False)
            mark = (price*(1-self.fee)-self.opening*(1+self.fee))/self.opening
            self.peak=max(self.peak,mark)
            reason=exit_reason(self.method,day!=self.entry,at,mark,self.peak)
            if reason:
                self.pending=(day,at,reason)
                self.sell(day,tape,at+self.lag,upper)
                return

    def step(self, day, panel, chosen):
        # A new order requires the previous exit to have filled before the decision.
        at = self.decision_minute
        if self.qty:
            self.advance(day,panel.get(self.symbol),600,at)
        if chosen:
            self.stats['signals'] += 1
            if self.qty:
                self.stats['occupied'] += 1
            else:
                self.enter(day,chosen)
        if self.qty:
            tape=panel.get(self.symbol)
            if self.pending and self.pending[:2]==(day,at):
                self.sell(day,tape,at+self.lag,1120)
            else:
                self.advance(day,tape,at,1120)
