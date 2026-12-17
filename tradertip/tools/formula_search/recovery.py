"""Predeclared long-only pullback and breakout hypotheses. Research only."""
import json


PEAK_REGISTRY = "5bf5e9efce597242028c0b5ce1af7ea7b1388e8e6e1ba14b3c9901f09618c5b6"


def proposals(template, symbols):
    names = sorted(set(symbols))
    if not names:
        raise ValueError("empty universe")
    trail = ("(position.peak_net_return >= 0.025 and "
             "position.peak_net_return - position.net_return >= 0.009) "
             "or position.net_return <= -0.018 or position.age_seconds >= 259200")
    trend = ("sma(bars.close, 16) > sma(bars.close, 48) * 1.008 and "
             "sma(bars.close, 48) > lag(sma(bars.close, 48), 8)")
    recovery = ("lag(bars.close, 1) <= lag(sma(bars.close, 8), 1) and "
                "bars.close > sma(bars.close, 8) and bars.close > lag(bars.high, 1)")
    breakout = ("bars.close > lag(high(bars.high, 32), 1) and "
                "lag(bars.close, 1) <= lag(high(bars.high, 32), 2) and "
                "bars.volume >= lag(sma(bars.volume, 16), 1) * 1.5")
    for number, minutes, name, trigger in (
            (940000001, 60, "Первое восстановление после отката H1", recovery),
            (940000002, 30, "Первое восстановление после отката M30", recovery),
            (940000003, 60, "Первый пробой на объёме H1", breakout)):
        rules = dict(template, atomRegistrySHA256=PEAK_REGISTRY,
                     universeFormula=f"bars({minutes}, " + ", ".join(map(json.dumps, names)) + ")",
                     entryFormula=trend + " and " + trigger, exitFormula=trail)
        yield dict(number=number, title=name, rules=rules, modes=dict.fromkeys(names, "long"))
