"""Independent sparse paired-outcome accounting, not a significance test."""
from collections import Counter
import re


def reference(d):
    assert set(d) == {"roster", "baseline", "candidate"}

    def collect(rows, is_roster):
        expected = {"period", "case_id"} if is_roster else {"period", "case_id", "correct"}
        assert isinstance(rows, list) and len(rows) <= 64
        out = {}
        for row in rows:
            assert set(row) == expected
            key = (row["period"], row["case_id"])
            assert all(isinstance(x, str) and re.fullmatch(r"[A-Za-z0-9_.-]{1,64}", x) for x in key)
            assert key not in out
            if not is_roster:
                assert type(row["correct"]) is bool
            out[key] = row if is_roster else row["correct"]
        return out

    roster = collect(d["roster"], True)
    baseline = collect(d["baseline"], False)
    candidate = collect(d["candidate"], False)
    assert baseline.keys() <= roster.keys() and candidate.keys() <= roster.keys()
    cases, counts = [], {}
    for key, row in roster.items():
        a, b = key in baseline, key in candidate
        coverage = {(True, True): "both", (True, False): "baseline_only",
                    (False, True): "candidate_only", (False, False): "neither"}[a, b]
        compare = "not_paired"
        if a and b:
            compare = "tie" if baseline[key] == candidate[key] else ("improved" if candidate[key] else "regressed")
        cases.append(dict(row, coverage=coverage, comparison=compare))
        totals = counts.setdefault(key[0], Counter())
        totals["roster"] += 1
        totals[coverage] += 1
        totals[compare] += 1
    return dict(cases=cases, periods=[
        dict(period_key=[period], **{label+"_count": totals[label] for label in
             ("roster","both","baseline_only","candidate_only","neither","improved","regressed","tie")})
        for period, totals in counts.items()
    ])
