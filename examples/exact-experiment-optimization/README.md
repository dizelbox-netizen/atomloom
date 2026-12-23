# Exact controlled experiments and optimization

Run the two equivalent editable formulas with synthetic typed inputs:

```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py "$(command -v atomloom)"
```

Compare each output with expected.json. The checker independently constructs direct factorial sign groups, block averages, aggregate ratios after removing each row, group-centered residuals, exhaustive small shipment matrices and machine assignments, plus actual boundary and refusal cases. No external effect. See ../../docs/exact-experiment-optimization.md.
