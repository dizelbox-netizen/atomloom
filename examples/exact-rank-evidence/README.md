# Editable exact rank evidence

Use the six visible native calls with synthetic fixture in either DSL:

```sh
atomloom run-text formula.loom --input input.json
atomloom run formula.json --input input.json
python3 check.py /path/to/atomloom
```

The independent checker uses pair enumeration, direct average ranks, variance decomposition, exact agreement counting and centered range-weighted rank residuals. Checks both DSL forms, extremal inputs and malformed refusals. The supplied values are synthetic; no statistical significance or empirical claim.
