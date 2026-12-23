# Exact probability and event planning

Six explicit pure mathematics operations in editable equivalent formulas:

```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py "$(command -v atomloom)"
```

Compare expected.json. Independent checker enumerates uniform labeled draws and Bernoulli truth assignments, reliability-tree leaf outcomes, group choice tuples (including zero-probability ties), direct lag-pair counts and all small cross-event lags. True cap fixtures use occupancy inclusion-exclusion and exact analytic probabilities. See ../../docs/exact-probability-event-planning.md for assumptions and no real-world claim.
