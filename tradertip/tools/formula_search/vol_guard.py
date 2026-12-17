"""Generate a new VOL study version. Never edit registered formulas or fill a missing correlation."""
PAIRS = (("loc", "lag(vr,1)", 21), ("gap", "body", 34), ("rng", "lag(rng,1)", 34),
         ("rr", "lag(rr,1)", 34), ("rng", "body", 34), ("abs(rr)", "vr", 21))
STD = "lag(std(raw,55),1)"
SCORE = "bounded((raw-lag(median(raw,55),1))/max(sd,0.000000001),-3,3)"


def guard(formula: str) -> str:
    """Only change the six known VOL features with existing validity gates."""
    feature, = [(x, y, n) for x, y, n in PAIRS if f"let(raw,corr({x},{y},{n})," in formula]
    x, y, n = feature
    old = f"let(sd,{STD},let(z,{SCORE},"
    history_gates = [f"let(valid,when(lag(sd,{h})>0.000000001 and lag(z,{h})>=-3 and " for h in (8, 12)]
    if (sum(formula.count(gate) for gate in history_gates) != 1 or
            formula.count("corr(") != 1 or formula.count(old) != 1 or
            formula.count("raw") != 4 or formula.count("sd") != 4 or
            formula.count("let(valid,when(lag(sd,") != 1 or
            formula.count("when(sd>0.000000001 and z>=-3") != 1 or
            not formula.startswith("signal(")):
        raise ValueError("unexpected VOL feature or validity test")
    # lag(std(raw,55),1) observes the current value and 55 previous ones.
    # The union of their overlapping n-bar inputs can contain isolated flat
    # intervals, so testing high/low on a single wider window would be wrong.
    varying = " and ".join(f"high({v},{n})>low({v},{n})" for v in (x, y))
    available = f"low(when({varying},1,0),56)>0"
    # when is lazy. The zero is the existing 'invalid sd' gate, never a
    # substitute for a correlation in the median, volatility or trade count.
    replacement = f"let(sd,when({available},{STD},0),let(z,when(sd>0.000000001,{SCORE},0),"
    return formula.replace(old, replacement)
