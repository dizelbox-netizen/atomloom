"""Recheck positive pairs together, keeping both development windows separate."""
import json
from decimal import Decimal

from ranking import combine
from search import ROOT, STATE, PERIODS, replay, save, sha, pack, pins


def main():
    evidence = ROOT / "docs/ui-audit/evidence/formula-search-2026-12-15"
    plan = json.loads((evidence / "study-plan.json").read_bytes())
    study = json.loads((evidence / "first-129.json").read_bytes())
    if sha(pack(plan)) != study["plan"]:
        raise ValueError("study revision mismatch")
    account = plan["scope"]["account"]
    scope = dict(plan["scope"], inputs=pins())
    folder = STATE / sha(pack(scope))
    results = dict(inputs=scope, origin=study["plan"], portfolios={})
    for period in PERIODS:
        # Do not filter on the other window, even for missing data.
        rows = []
        for r in study["ranking"]:
            metrics = [r["metrics"][period + str(t)] for t in (2, 5)]
            if all(m["NetRub"] is not None and min(Decimal(m["NetRub"]), Decimal(m["ClosedNetRub"])) > 0 for m in metrics):
                rows.append(plan["cases"][r["key"]])
        if not rows:
            continue
        selection = combine(account, rows)
        data = [replay(folder, selection, p) for p in PERIODS]
        results["portfolios"][period] = dict(selection=selection, receipts=data)
        print(period, len(rows), [(run["Period"], run["Delay"], run["Formula"]["Closed"],
                                   run["Formula"]["NetRub"]) for d in data for run in d["Runs"]], flush=True)
    save(evidence / "shared-account.json", results)


if __name__ == "__main__":
    main()
