# Exact mathematical construction and matched study receipts

These six independent editable steps use only native registered atoms. The fixture is synthetic.

```sh
atomloom run-text formula.loom --input input.json
atomloom run formula.json --input input.json
python3 check.py /path/to/atomloom
```

The first step computes the central derivative stencil [−1/2,0,1/2]; the second and third give formal reciprocal and inverse coefficients; the last three summarize separate matched binary, ranked and stratified study designs. No sampling, significance test, physical measurement or external side effect is performed. Compare output to `expected.json`. The checker independently verifies exact centered moments, truncated product/composition identities, within-block conditional variances, and finite hypergeometric distributions (or indicator covariance for extreme counts). It checks both DSLs including limits, degeneracy and malformed inputs.
