# Finite optimization and certificate Lab

Open formula.loom or formula.json in Workspace. Inspect each of the
eleven transparent pure operations, apply input.json, and explicitly
Preview. Expected output contains exact integer and rational witnesses,
including infeasible subsets, valid or invalid supplied certificates,
a determinant counterexample, bounded directed circulation, cost
assignment, scenario recourse, and a violated binary cover cut.
All data is synthetic: no external service, real operational decision
or unbounded optimization claim.

Run python3 check.py --oracle-only for the independent reference.
After reviewed integration, python3 check.py /path/to/atomloom checks
both formula representations and 115 positive/22 refusal test cases.
Native tests have not yet run in this source-only overlay.
