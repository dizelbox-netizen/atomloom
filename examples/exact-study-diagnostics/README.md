# Exact study diagnostics

Equivalent editable formulas with explicit synthetic study observations:

```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py "$(command -v atomloom)"
```

Compare expected.json. The independent checker uses direct group means, centered population moments, explicit propensity weighting, exhaustive donor-grid tuples, direct centered local regressions and per-cluster residual sums; actual bounds and whole refusals included. These are descriptive diagnostics with explicit assumptions, not established causal effects. See ../../docs/exact-study-diagnostics.md.
