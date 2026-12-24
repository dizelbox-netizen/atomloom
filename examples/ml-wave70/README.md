# Finite machine-learning laboratory

Synthetic points demonstrate deterministic Lloyd k-means, exhaustive
k-medoids, three cluster diagnostics and B-cubed agreement. Separate
synthetic rows fit a weighted Gini stump, Bernoulli naive Bayes and
equal-prior LDA, produce a finite conformal class set, and measure exact
fixed-linear-model permutation importance.

Example: k-means SSE 4, medoids squared objective 8, CH 8, Dunn² 4,
B-cubed 2/3, stump gain 4/9, posterior 3/4 for the indicated class,
conformal all-class rank boundary, and feature-0 MSE importance 4/3.
No claim of generalization or coverage for actual data.

The independent Python oracle uses exhaustive medoid subsets,
pairwise scatter/covariance identities, per-item set intersections,
weighted pair Gini, direct probability products, cofactor inverse for
small LDA and brute permuted full model predictions. Raw stdout and
type-exact JSON must agree in both formula forms.

```sh
python3 -B check.py --oracle-only
python3 -B check.py /absolute/path/to/atomloom EXPECTED_BINARY_SHA256
```

Standalone oracle ran: 97 case oracles and eleven-operation fixture.
Native dual-DSL, 12 whole refusals and focused Go checks remain pending.
