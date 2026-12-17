"""Closed M15 range tests. No account connection or automatic publication."""
import json
import re
from trading_windows import entry_clock

REGISTRY = "b55b2f2dd7eb44bc6ca72d95158893747cffb538bee02ebaecfb91a796badadd"
FIRST_ID = 975000001
CLOCK = "(clock.hour_msk * 60 + clock.minute_msk)"
FROM, UNTIL = 720, 975
CLOSE = 1095


def proposals(symbols):
    names = sorted(symbols)
    if not names or len(names) != len(set(names)) or not all(re.fullmatch(r"[A-Z0-9][A-Z0-9-]{0,15}", x) for x in names):
        raise ValueError("expected unique tickers")
    universe = "bars(15, " + ", ".join(map(json.dumps, names)) + ")"
    upper, lower = "lag(high(bars.high, 6), 1)", "lag(low(bars.low, 6), 1)"
    # Use the previous six complete bars as reference. Neither the range nor
    # the volume baseline includes the trigger bar. Do not bridge sessions.
    common = (f"{CLOCK} == lag({CLOCK}, 6) + 90 and bars.close > bars.open "
              "and bars.close > (bars.high + bars.low) / 2")
    directions = [
        ("Возврат в диапазон", f"bars.low < {lower} and bars.close > {lower} and bars.close <= {upper}"),
        ("Пробой диапазона", f"bars.close > {upper}"),
    ]
    conditions = [
        ("объём", "bars.volume >= lag(sma(bars.volume, 6), 1) * 1.5 and bars.volume > 0"),
        ("тренд", "lag(bars.close, 1) > lag(bars.open, 6)"),
        ("размах", f"{upper} >= {lower} * 1.012"),
    ]
    leave = (f"position.net_return <= -0.015 or position.net_return >= 0.025 or {CLOCK} >= {CLOSE}"
             " or position.age_seconds >= 25200")
    for family, (action, trigger) in enumerate(directions):
        for mask in range(8):
            selected = [(label, rule) for i, (label, rule) in enumerate(conditions) if mask & (1 << i)]
            term = " and ".join([common, trigger] + [rule for _, rule in selected])
            enter = f"when({entry_clock(FROM, UNTIL)}, when({term}, 1, 0), 0) > 0"
            title = action + " M15 · " + (" + ".join(k for k, _ in selected) or "ценовой контроль")
            yield dict(number=FIRST_ID + family * 8 + mask, title=title, modes=dict.fromkeys(names, "long"),
                       rules=dict(atomRegistrySHA256=REGISTRY, universeFormula=universe,
                                  entryFormula=enter, exitFormula=leave))
