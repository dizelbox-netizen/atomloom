"""Check fixed M15 history depth once per shared calendar, before running formulas.

This read-only diagnostic consumes bar counts, never returns an execution or
trial status, and makes no inference about which conditional branches run.
The caller must verify identical minute pins, policy and history breaks first.
"""
import argparse
from bisect import bisect_right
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


def history_budget(index, start, needed, limit=180):
    """Minimum prior sessions for the window to fit by the last eligible close.

    A no-trade day consumes calendar depth but supplies no bars. For an
    incomplete prefix report a gap, never extrapolate from subsequent bars.
    This is an offline diagnostic, not permission to truncate or skip a trial.
    """
    days, tickers, sums, calendar = index
    if start not in calendar or needed < 1 or limit < 1:
        raise ValueError('Проверьте дату начала, размер окна и лимит истории')
    gaps = {}
    longest = 0
    checked = 0
    for i in range(days.index(start), len(days)):
        day = days[i]
        for ticker in tickers:
            _, today, closed, _, _ = calendar[day][ticker]
            if closed:
                continue
            checked += 1
            seq = sums[ticker]
            first = max(0, i - limit)
            target = seq[i] + today - needed
            if seq[first] > target:
                gaps.setdefault(day, {})[ticker] = seq[first] - target
                continue
            # Pick the latest valid start, even across a plateau of suspended days.
            left = bisect_right(seq, target, first, i + 1) - 1
            longest = max(longest, i - left)
    return dict(checked=checked, minimumSessions=longest if checked and not gaps else None,
                shortDays=len(gaps), missingBars=gaps)


def inspect_loaded_history(rows, days, symbols, needed, retention, bars_per_day):
    """Check the worker's measured tapes, including ticker-specific warmup.

    Fixed-calendar prefix sums cannot represent suspensions skipped separately
    for each ticker. Validate the full scored grid and its rolling counts
    before reporting whether the window fits at the first and last close.
    A covered window is not proof of a computed signal or a profitable trade.
    """
    if (needed < 1 or retention < 1 or bars_per_day < 1 or not days or
            list(days) != sorted(set(days)) or not symbols or len(set(symbols)) != len(symbols)):
        raise ValueError('Проверьте календарь, список бумаг и длину окна')
    grid = {}
    for r in rows:
        key = r['day'], r['ticker']
        before, last, count, prior = (int(r[k]) for k in ('before', 'throughEntry', 'today', 'priorSessions'))
        if (key in grid or r['closed'] not in ('true', 'false') or not 0 <= prior <= retention or
                not 0 <= before <= prior * bars_per_day or not 0 <= last-before <= count <= bars_per_day or
                (r['closed'] == 'true' and count)):
            raise ValueError('Некорректная глубина истории или повтор строки')
        grid[key] = before, last, count, prior, r['closed'] == 'true'
    if len(grid) != len(days) * len(symbols):
        raise ValueError('Неполный календарь или лишние строки')
    first_short, last_short, no_close = {}, {}, {}
    skipped = eligible = 0
    minimum = None
    for sym in symbols:
        previous = None
        counts = []
        for i, day in enumerate(days):
            if (day, sym) not in grid:
                raise ValueError('Дата или бумага не совпадает с планом')
            before, last, count, prior, closed = grid[day, sym]
            if previous is not None:
                total, history = previous
                drop = total - before
                if (prior != min(history + 1, retention) or
                        not 0 <= drop <= (bars_per_day if history == retention else 0) or
                        (i > retention and drop != counts[i-retention-1]) or
                        (i == retention and before != sum(counts))):
                    raise ValueError('История прервалась или расходится с числом загруженных свечей')
            previous = before + count, prior
            counts.append(count)
            if closed:
                skipped += 1
            elif last == before:
                no_close.setdefault(day, []).append(sym)
            else:
                eligible += 1
                minimum = before if minimum is None else min(before, minimum)
                if before + 1 < needed:
                    first_short.setdefault(day, {})[sym] = needed - before - 1
                if last < needed:
                    last_short.setdefault(day, {})[sym] = needed - last
    return dict(eligible=eligible, certifiedClosed=skipped, minimumPriorBars=minimum,
                missingAtFirst=first_short, missingAtLast=last_short, noClose=no_close)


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

