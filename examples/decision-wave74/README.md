# Multiobjective research laboratory

Synthetic objective sets, costs, decision signals and benchmark results
demonstrate dominated hypervolume, epsilon/IGD, empirical attainment,
four multi-criteria decision screens, finite preference-weight robustness,
EVSI and Dolan–Moré performance profiles.

The exact example includes hypervolume 12 (duplicate exclusives zero),
epsilon 1, squared IGD 1, attainment 2/3 at the first query, Chebyshev
score 1, TOPSIS ratio 26/47 for the third alternative, PROMETHEE three-way
tie, weight-grid fractions [7/15,1/15,7/15], EVSI 2 (net 1), and benchmark
fractions with all-failed problems counted in denominator. These are
model results, not evidence of real algorithm superiority or a decision
recommendation.

The independent Python oracle uses inclusion-exclusion hypervolume,
explicit set comparisons, rational normalization and cross-product
TOPSIS rank checks, exhaustive weight products, conditional signal
probabilities and direct performance inequalities. Both DSL raw stdout
and exact typed JSON must agree.

```sh
python3 -B check.py --oracle-only
python3 -B check.py /absolute/path/to/atomloom EXPECTED_BINARY_SHA256
```

Standalone oracle ran: 100 case oracles and eleven-operation fixture.
Native dual-DSL, 12 whole refusals and focused Go checks remain pending.
