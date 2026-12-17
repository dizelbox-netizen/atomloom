"""Check fixed M15 history depth once per shared calendar, before running formulas.

This read-only diagnostic consumes bar counts, never returns an execution or
trial status, and makes no inference about which conditional branches run.
The caller must verify identical minute pins, policy and history breaks first.
"""
import argparse
import csv
import gzip
import json
from collections import Counter, defaultdict
from pathlib import Path


def index_calendar(rows, reference_history):
    calendar = defaultdict(dict)
    for row in rows:
        day = row['day']
        ticker = row['ticker']
        n, available, before = (int(row[k]) for k in ('today', 'throughEntry', 'before'))
        if (ticker in calendar[day] or not 0 <= available - before <= n or before < 0 or
                row['closed'] not in ('true', 'false') or (row['closed'] == 'true' and n)):
            raise ValueError('Некорректное число свечей или повтор даты и бумаги')
        calendar[day][ticker] = (n, available - before, row['closed'] == 'true',
                                 int(row['priorSessions']), before)
    if not calendar or reference_history <= 0:
        raise ValueError('Нет календаря или не задан период прогрева')
    tickers = sorted(next(iter(calendar.values())))
    sums = {s: [0] for s in tickers}
    days = sorted(calendar)
    for i, day in enumerate(days):
        if sorted(calendar[day]) != tickers:
            raise ValueError('Состав бумаг изменился')
        for ticker in tickers:
            n, _, _, prior, before = calendar[day][ticker]
            seq = sums[ticker]
            if prior != min(i, reference_history) or seq[i] - seq[i - prior] != before:
                raise ValueError('История прерывается или не совпадает с расчётчиком')
            seq.append(seq[i] + n)
    return days, tickers, sums, calendar


def inspect(index, start, history, needed):
    days, tickers, sums, calendar = index
    if history < 1 or needed < 1 or start not in calendar:
        raise ValueError('Проверьте дату начала и длину окна')
    risk = {}
    for i in range(days.index(start), len(days)):
        day = days[i]
        missing = []
        for s in tickers:
            _, today, closed, _, _ = calendar[day][s]
            # A confirmed no-trade day adds no bars and has no entry decision.
            if not closed and sums[s][i] - sums[s][max(0, i - history)] + today < needed:
                missing.append(s)
        if missing:
            risk[day] = missing
    return risk


def report(directory):
    with gzip.open(directory / 'depth.csv.gz', 'rt') as f:
        idx = index_calendar(csv.DictReader(f), 112)
    with (directory / 'family.csv').open() as f:
        group = list(csv.DictReader(f))
    # After the shared warmup break, all 24 plans have exactly this suffix.
    # Never extend this shortcut to unrelated schedules or missing dates.
    if (idx[0][0] != '2025-10-17' or idx[0][-1] != '2026-12-02' or len(idx[0]) != 376 or
            len(idx[1]) != 15 or len(group) != 24 or len({r['job'] for r in group}) != len(group)):
        raise ValueError('Нужна повторная сверка календарей')
    results = []
    for row in group:
        history, needed = int(row['history']), max(int(row['bars']), int(row['clock']))
        risk = inspect(idx, '2025-12-12', history, needed)
        results.append(dict(job=row['job'], history=history, needed=needed, riskDays=len(risk),
                            allTradingDays=328, byTicker=Counter(s for day in risk.values() for s in day),
                            firstRisk=min(risk, default=None), lastRisk=max(risk, default=None)))
    return results


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('directory', type=Path, help='Общие календари RV5 с проверенными хешами')
    args = parser.parse_args()
    print(json.dumps(report(args.directory), indent=2))

