"""Frozen, long-only hypotheses. The experiment has no access to order submission."""
import json
from trading_windows import entry_clock

REGISTRY = "b55b2f2dd7eb44bc6ca72d95158893747cffb538bee02ebaecfb91a796badadd"
CLOCK = "(clock.hour_msk * 60 + clock.minute_msk)"
START, END = 690, 990
FIRST_NUMBER = 974000001

def proposals(symbols):
    """All temporal comparisons use closed bars only, in Moscow time."""
    if not symbols or len(set(symbols)) != len(symbols):
        raise ValueError("expected distinct instruments")
    number = FIRST_NUMBER
    for minutes in (5, 15):
        n = 60 // minutes
        # Do not import the previous session's decline into the opening bars.
        same_hour = f"{CLOCK} == lag({CLOCK}, {n}) + 60"
        previous = f"lag(high(bars.high, {n}), 1)"
        trough = f"low(bars.low, {n})"
        for drop, factor in ((1, "0.99"), (2, "0.98")):
            # The latest bar may confirm a recovery or retake the previous
            # high. Require the price to remain in the lower half of the swing.
            common = (f"{same_hour} and {trough} <= {previous} * {factor} "
                      f"and bars.close < ({previous} + {trough}) / 2 "
                      "and bars.close > bars.open and bars.close > lag(bars.close, 1)")
            tests = {
                "wick": (f"bars.low == {trough} and bars.close > (bars.high + bars.low) / 2 "
                         f"and bars.volume > lag(sma(bars.volume, {n}), 1)"),
                "reclaim": ("bars.close > lag(bars.high, 1) and lag(bars.close, 1) <= lag(bars.high, 2) "
                            "and bars.low >= lag(bars.low, 1)"),
            }
            for kind, trigger in tests.items():
                clock = entry_clock(START, END)
                enter = f"when({clock}, when(({common}) and ({trigger}), 1, 0), 0) > 0"
                for exit_name, out in (
                    ("day", f"position.net_return <= -0.012 or position.net_return >= 0.018 or {CLOCK} >= 1095"),
                    ("swing", "position.net_return <= -0.018 or position.net_return >= 0.035 or position.age_seconds >= 172800"),
                ):
                    universe = f"bars({minutes}, " + ", ".join(map(json.dumps, sorted(symbols))) + ")"
                    title = ("Выкуп минимума" if kind=="wick" else "Возврат выше предыдущей свечи")
                    title += f" M{minutes} · снижение {drop}% · "+ ("до вечера" if exit_name=="day" else "до двух суток")
                    rules = dict(atomRegistrySHA256=REGISTRY, universeFormula=universe, entryFormula=enter, exitFormula=out)
                    yield dict(number=number, title=title, modes=dict.fromkeys(sorted(symbols), "long"), rules=rules)
                    number += 1
