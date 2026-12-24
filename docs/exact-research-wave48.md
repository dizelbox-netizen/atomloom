# Robust location, missing outcome bounds, estimability, and clustering agreement

All four are deterministic pure operations with bounded typed contracts
and exact integer or reduced rational results
`{"numerator":"…","denominator":"…"}`. Whole-input refusals and context
cancellation apply. These are research primitives; none chooses a deployed
model, verifies data provenance, or asserts statistical significance.

* `metrics.huber_location_interval_int`: `samples` signed int64
  array length 1–1024, `delta` positive int64. Sweep widened sorted
  breakpoints xᵢ±δ of Σclip(xᵢ−m,−δ,δ), whose continuous monotone score
  is zero over the set of minimizers. Returns sample count, lower and
  upper minimizers, canonical midpoint, and exact doubled Huber loss
  Σ[r² for |r|≤δ; 2δ|r|−δ² otherwise]. A flat optimum is preserved,
  never hidden by selecting an endpoint. δ is caller-supplied in
  measurement units; no fitted scale, outlier culling, or confidence
  interval. For [0,10] with δ=2 the entire interval [2,8] minimizes
  the objective (midpoint 5, doubled loss 32).
* `metrics.paired_brier_missing_outcome_bounds_int`: 1–512 closed
  rows `{left_score:int64,right_score:int64,event:string}` where event
  is positive, negative or unknown and both integer scores are between
  zero and the common positive `scale`, inclusive. For observed outcomes,
  evaluate exact squared probability error. For unknown outcomes,
  evaluate both possible binary labels against both models together.
  Returns sample/unknown counts, sharp lower/upper mean Brier loss
  for each model and sharp paired right-minus-left mean Brier bounds.
  The latter are extrema of per-case **paired** differences, not
  subtraction of marginal interval endpoints. The sign is explicit:
  right_always_higher_loss, left_always_higher_loss, always_equal_loss,
  sign_not_identified. These are attainable finite-sample bounds for
  unrestricted missing labels, not random missingness, inferential
  uncertainty, or model deployment advice.
* `design.audit_linear_contrast_estimability_int`: `matrix` 1–32
  observed design rows and 1–16 parameter columns; `contrasts` 1–32 rows
  of matching width; all entries signed int64. Exact RREF of the
  transpose identifies row span/rank while tracking row operations.
  Returns dimensions, rank and each contrast's ordinal, estimability,
  and a certificate: if estimable, rational `row_weights` with
  Xᵀw=c (earliest independent row basis, other weights zero) and
  null `null_witness`; if not, null row_weights and normalized rational
  v with Xv=0 and cᵀv=1. The null witness proves that two parameter vectors
  producing identical modeled observations can have different contrast
  values. This is algebraic estimability for supplied design points,
  not a fitted model, statistical power, estimate, or proof of a causal
  effect. No design assumptions about real treatments are inferred.
* `metrics.adjusted_rand_index_exact`: 2–2048 closed rows
  `{id:string,left:string,right:string}` representing identical objects
  under two partitions, each identifier unique, every string nonempty
  valid UTF-8 ≤256 bytes. Cluster names are arbitrary labels.
  Return sample/pair counts, pairs co-clustered by both, only left,
  only right, or neither, plus adjusted-Rand-defined Boolean and exact
  adjusted Rand index. With N total pairs, S common co-clustered pairs,
  A/B left/right co-clustered counts, index =
  (2NS−2AB)/(N(A+B)−2AB), denominator zero yields null (no arbitrary
  convention for degenerate partitions). Label permutation preserves
  the result, which measures clustering agreement after contingency
  chance adjustment, not semantic correctness, split/merge lineage,
  or statistical significance.

See the [four-operation example](../examples/exact-research-wave48/README.md)
for editable fixtures and independent exact oracles. Potential practical
labs include outlier-sensitive estimator selection, paired classifier
evaluation with unresolved outcomes, experiment contrast review after
missing design cells, and reproducibility of two clustering pipelines.
