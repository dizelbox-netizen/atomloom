"""Research revision for RV5-022. Reject an incompatible source instead of editing it."""
from hashlib import sha256

ENTRY_SHA = 'd3e380d143d2bf20306fe4a221b88aefc17653bff6f348b6cb36a5443c37bce7'
FEATURE = "corr(rr,lag(loc*vr,1),34)"
WINDOW = "lag(std(a,55),1)"
ZSCORE = "(a-lag(median(a,55),1))/max(sa,0.000000001)"


def changes(term: str) -> str:
    # Exactly 33 adjacent comparisons cover 34 observations. All operands
    # are small integers, so aligned sum blocks preserve exact counts.
    # Count equal pairs. The closed-bar compiler recognizes when(test,1,0)
    # as an exact, alignment-independent sum on existing r805 workers.
    return f"sumw(when({term}==lag({term},1),1,0),33)<33"


VARYING = changes("rr") + " and " + changes("lag(loc*vr,1)")
AVAILABLE = f"sumw(when({VARYING},1,0),56)==56"


def guard(entry: str) -> str:
    if sha256(entry.encode()).hexdigest() != ENTRY_SHA:
        raise ValueError("unrecognized RV5-022 entry")
    required = (f"let(a,{FEATURE},", f"let(sa,{WINDOW},", f"let(za,{ZSCORE},",
                "let(ready,when(sa>0.000000001 and ", "let(v,when(lag(ready,12)>0 and ",
                "when(ready>0 and k>=144 and ")
    if any(entry.count(part) != 1 for part in required):
        raise ValueError("unexpected RV5 eligibility gates")
    # Check each of the 56 overlapping windows before evaluating any corr.
    # A zero sd disables ready, including the delayed training row. Neither
    # the median nor the standard deviation receives a synthetic correlation.
    return entry.replace(WINDOW, f"when({AVAILABLE},{WINDOW},0)").replace(
        ZSCORE, f"when(sa>0.000000001,{ZSCORE},0)")
