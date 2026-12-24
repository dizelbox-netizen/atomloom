# Time-series laboratory

Synthetic sequences demonstrate two distinct alignments, recurrence
quantification, overlapping variance ratios, seasonal decomposition,
three exact segments, conditional AR regression, strict stability of
a supplied characteristic polynomial, scalar filter and smoother, HP
trend and DFA squared fluctuation.

The composed JSON and text formulas expose all ports; expected results
are exact. The independent Python reference enumerates tiny alignment
paths and segmentation cuts, unions recurrent cells in minimum-length
windows, uses direct overlapping drift sums, forward elimination/back
substitution, an independent second-order Jury check, full batch Gaussian
conditioning (not filter/smoother recursion), and direct OLS residual
identities for DFA. Raw CLI stdout and type-exact JSON must agree.

```sh
python3 -B check.py --oracle-only
python3 -B check.py /absolute/path/to/atomloom EXPECTED_BINARY_SHA256
```

Standalone oracle ran: 99 case oracles and eleven-operation fixture.
Native dual-DSL, 11 whole refusals and focused Go checks remain pending.
