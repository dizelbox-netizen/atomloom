"""Lagged, per-instrument RV5 estimates from executions. No broker or registry access."""
from collections import defaultdict, deque
from dataclasses import dataclass
from math import fsum, sqrt
from typing import NamedTuple, Optional

RULES = ('target', 'expectation', 'resilient')


class Feature(NamedTuple):
    symbol: str
    minute: int
    code: int  # 0 unavailable; 1..4 regime; add 4 if volume and range permit entry

    @property
    def group(self):
        return (self.code - 1) % 4 if self.code else -1


class Outcome(NamedTuple):
    base: Optional[float]
    stress: Optional[float]


class Estimate(NamedTuple):
    count: int
    group_count: int
    days: int
    lower: float
    frequency: float


class Signal(NamedTuple):
    symbol: str
    minute: int
    group: int
    score: float
    base: Estimate
    stress: Optional[Estimate]


@dataclass(frozen=True)
class Daily:
    day: str
    values: tuple


def daily_values(events, target=.03):
    series = [[[] for _ in range(5)] for _ in range(2)]
    for feature, outcome in events:
        if not feature.code:
            continue
        for cost, ret in enumerate(outcome):
            if ret is not None:
                series[cost][feature.group].append(ret)
                series[cost][4].append(ret)
    return tuple(tuple((len(xs), fsum(xs) / len(xs), sum(x >= target for x in xs))
                       if xs else (0, 0., 0) for xs in groups) for groups in series)


def estimate(samples, cost, group):
    population = [s.values[cost][4] for s in samples if s.values[cost][4][0]]
    matches = [s.values[cost][group] for s in samples if s.values[cost][group][0]]
    count = sum(n for n, _, _ in population)
    conditional = sum(n for n, _, _ in matches)
    days = len(matches)
    if days < 12 or conditional < 48 or count < 96:
        return None
    prior = fsum(x for _, x, _ in population) / (len(population) + 3)
    mean = fsum(x for _, x, _ in matches) / days
    se = sqrt(fsum((x-mean)**2 for _, x, _ in matches) / (days * (days-1)))
    lower = (days*mean + 2*prior)/(days+2) - .3*se
    return Estimate(count, conditional, days, lower, sum(k for _, _, k in matches) / conditional)


class WalkForward:
    """One update per completed stock session. The selector accepts features only."""

    def __init__(self, roster, target=.03):
        if target not in (.03,.04):
            raise ValueError('unsupported target')
        self.target = target
        self.order = {s: i for i, s in enumerate(roster)}
        if not self.order or len(roster) != len(self.order):
            raise ValueError('roster')
        self.history = {s: deque(maxlen=42) for s in roster}
        self.last = ''

    def select(self, day, features):
        if day <= self.last:
            raise ValueError('future observations')
        ranked = defaultdict(list)
        estimates = {}
        for f in features:
            if f.symbol not in self.order or f.code not in range(9) or f.minute not in range(630,901,15):
                raise ValueError('unexpected feature')
            if f.code < 5:
                continue
            key = f.symbol, f.group
            if key not in estimates:
                estimates[key] = tuple(estimate(self.history[f.symbol], c, f.group) for c in (0, 1))
            base, stress = estimates[key]
            if not base or base.lower <= .0005:
                continue
            s = Signal(f.symbol, f.minute, f.group, base.lower, base, stress)
            ranked['expectation'].append(s)
            if base.frequency >= .1:
                ranked['target'].append(s)
            if stress and stress.lower > 0:
                ranked['resilient'].append(s._replace(score=min(base.lower, stress.lower)))
        def rank(s):
            return s.minute, -s.score, self.order[s.symbol]
        # Future ticks never displace a signal from an earlier decision time.
        return {k: min(xs, key=rank) for k, xs in ranked.items()}, estimates

    def settle(self, day, rows):
        if day <= self.last:
            raise ValueError('duplicate or unordered session')
        grouped = defaultdict(list)
        seen = set()
        for feature, outcome in rows:
            identity = feature.symbol, feature.minute
            if identity in seen or feature.symbol not in self.order:
                raise ValueError('duplicate or unknown stock')
            seen.add(identity)
            grouped[feature.symbol].append((feature, outcome))
        for symbol, items in grouped.items():
            self.history[symbol].append(Daily(day, daily_values(items, self.target)))
        self.last = day
