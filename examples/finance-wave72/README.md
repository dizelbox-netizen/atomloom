# Retrospective finance research laboratory

Synthetic integer inputs demonstrate boundary TWR and Dietz, Brinson
attribution, Euler variance contributions, tied-tail expected shortfall
allocation, active tracking risk, lower/upper moments, exact periodic
cashflow duration, saved execution cost, hypothetical turnover and finite
sample-variance grid search. No real assets, market quotes, accounts or
orders. These outputs are mathematical examples, not return projections.

Exact fixture: TWR 21/100 (synthetic periods, not annualized), Dietz
22/105, attribution active 11/100, variance 1/25 with signed contributions
3/25 and −2/25, tail loss 4 with tied boundary fraction 3/4, PV 110,
historical synthetic shortfall 4, one-way turnover 1/10, feasible grid
winner [2,2] under supplied sample rows.

The independent reference uses direct factor chains, full covariance
matrix, whole-tie proportional tail masses, analytic PV derivatives,
paper-vs-realized execution arithmetic, positive delta sums and exhaustive
weight products. Raw CLI stdout parity and exact typed JSON are checked.

```sh
python3 -B check.py --oracle-only
python3 -B check.py /absolute/path/to/atomloom EXPECTED_BINARY_SHA256
```

Standalone oracle ran: 101 case oracles and eleven-operation fixture.
Native dual-DSL, 12 whole refusals and focused Go checks remain pending.
