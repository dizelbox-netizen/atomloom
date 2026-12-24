# Exact uncertainty and robust-estimation lab

Synthetic interval pairs and finite samples demonstrate sharp
continuous interval variance/covariance bounds, integer-completion
Kendall tau-a, explicitly grouped median-of-means, unscaled Qn/Sn/Shamos,
minimum covariance determinant subset, least trimmed squares, affine
quantile and minimax regression, observed-pair consensus and delete-k
variance sensitivity.

Example: interval variance [2,25/2], covariance [0,3], tau-a [0,1],
median-of-means 4, pair scales 2/2/4, covariance determinant 1/12,
trimmed SSE0, pinball loss1/2, minimax residual1/2, and delete-one
variance range [1,19]. These are exact finite-sample diagnostics,
not population bounds or regression validity.

Independent Python reference uses exhaustive active faces for
continuous minimum variance, endpoint/cell enumeration, pairwise
covariance and Leibniz determinant, direct regression residual
criteria, signed active-constraint Chebyshev LP oracle, and subset
enumeration. Both DSL raw stdout and type-exact JSON checked.

```sh
python3 -B check.py --oracle-only
python3 -B check.py /absolute/path/to/atomloom EXPECTED_BINARY_SHA256
```

Standalone oracle ran: 100 case oracles and eleven-operation fixture.
Native dual-DSL, 11 whole refusals and focused Go checks remain pending.
