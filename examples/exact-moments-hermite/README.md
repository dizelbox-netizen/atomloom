# Editable exact moments and model representations

Run or inspect the equivalent sources with the synthetic fixture:

```sh
atomloom run-text formula.loom --input input.json
atomloom run formula.json --input input.json
python3 check.py /path/to/atomloom
```

Six visible native calls compute area moments, spatial area squared, global Hermite coefficients, finite matrix sum, Bernoulli conditional marginals and rank-grid counts. The independent oracle uses simplex triangle integrations, Gram determinant, direct polynomial value/derivative constraints, separate binary-exponent matrix powers, explicit success-set probabilities and direct pairwise ranks. No real observations, network or external effects.
