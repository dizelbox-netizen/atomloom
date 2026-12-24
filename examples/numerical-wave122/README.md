# Numerical research and parameter sensitivity

Open formula.loom or formula.json, use input.json in Workspace. Inspect every primitive and its typed result. The synthetic inputs illustrate polynomial interpolation/approximation, moment quadrature, parameter tradeoffs, finite factor sensitivity and coordinate-local search. They are numerical models, not empirical predictions.

Run independent source oracle: `python3 check.py --oracle-only`. After approved registration/build, `python3 check.py /path/to/exact/atomloom` checks both DSLs against exact independent outputs, including refusals. Native verification is pending. Expected.json is an independent oracle, not a native run receipt. Contracts and limitations: ../../docs/numerical-wave122.md.
