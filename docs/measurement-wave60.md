# Measurement science and laboratory diagnostics

Eight pure exact arithmetic operations on supplied measurements. Use them
to examine an editable model of a calibration or manufacturing lab; none
identifies a real instrument, certifies a product or supports a clinical,
financial or regulatory decision by itself.

All samples, coefficients, bounds and covariance entries are signed JSON
int64 integers. All arithmetic widens to exact rational numbers; rational
strings use reduced numerator/denominator (an integer has no slash). No
floating point or square-root rounding. Null denotes an undefined ratio,
not a zero. Rectangles must be complete and balanced, no missing entries
or implicit imputation. Cancellation is checked on parsing, in bounded
outer work loops and before returning; no partial output. Tensor axes cap
16 each (4096 measurements); laboratories cap 32 groups of 2–64
replicates each; covariance dimension 1–16; other sample/record arrays
cap 1024. Input outside a stated shape or domain refuses the whole atom.

* `metrics.crossed_gauge_random_effects_int(measurements)`:
  balanced tensor [part][operator][replicate], each dimension 2–16.
  Classical two-way random-effect method-of-moments decomposition with
  interaction. Outputs part/operator/interaction/repeat mean squares and
  corresponding four variance component estimates. With p parts, o
  operators, r replicates, component estimates are
  (MS_part−MS_interaction)/(o r), (MS_operator−MS_interaction)/(p r),
  (MS_interaction−MS_repeat)/r, and MS_repeat.
  Negative method-of-moments estimates are **retained**, not clipped or
  interpreted as physical negative variances. Experimental random-effects,
  independent errors and balanced design are caller assumptions.
* `metrics.nested_gauge_random_effects_int(measurements)`: tensor
  [lab][part-within-lab][replicate], same bounds, different model: parts
  in different labs are distinct, not crossed. Outputs lab/nested-part/
  repeat mean squares and component estimates
  (MS_lab−MS_nested)/(parts-per-lab × r), (MS_nested−MS_repeat)/r,
  and MS_repeat. Retains signed estimates. Not a crossed gauge study;
  cannot separate lab and part effects if the caller actually reused
  parts but marked them nested.
* `metrics.linear_covariance_uncertainty_int(coefficients,covariance)`:
  exact propagated variance cᵀΣc, rank and ordered LDL diagonal pivots for
  a symmetric positive-semidefinite covariance matrix. Exact Schur
  elimination permits zero pivots only if the remaining pivot row is
  zero; nonsymmetric/indefinite input refuses. Coefficients and covariance
  must use consistent units supplied by caller. No claim of valid
  instrument uncertainty, correlation estimates or nonlinear propagation.
* `metrics.guarded_tolerance_decisions_int(rows,lower,upper)`:
  closed rows {value,uncertainty}; lower strictly less than upper and
  uncertainty nonnegative. The closed measurement interval
  [value−uncertainty,value+uncertainty] classifies as inside when wholly
  within closed tolerance; outside when disjoint; otherwise indeterminate.
  Touching an external interval endpoint is indeterminate unless wholly
  inside. Emits original ordinal, exact endpoints, decision. Uncertainty
  is a **caller-supplied hard interval**, not a confidence level.
* `metrics.process_capability_squared_int(samples,lower,upper)`:
  sample mean and unbiased sample variance (n≥2); Cp²=(upper−lower)²/
  (36s²), Cpk²=min(mean−lower,upper−mean)²/(9s²), Cpk sign separately
  (−1,0,1). Zero sample s² returns all three capability fields null.
  Conventional moment capability indices use a stable process and normal
  model for yield interpretation; this atom does not test stability,
  normality, process improvement or defect rates.
* `metrics.mandel_interlaboratory_diagnostics_int(groups)`: equal
  replicate count across ≥2 labs, each ≥2 observations. Per-lab ordinal
  and signed h (square and sign): deviation of lab mean from grand mean
  standardized by sample SD of lab means. k² = lab sample variance /
  mean lab sample variance. Undefined h² and sign or k² are null when
  denominator zero. No critical values, significance or outlier decision.
* `metrics.cochran_variance_concentration_int(groups)`: largest sample
  variance divided by sum of sample variances for same balanced group
  contract. Includes all tied largest group ordinals and largest
  variance. All-zero variance gives null ratio and all ordinals; no
  critical values, significance or automatic outlier labeling.
* `metrics.deming_fit_algebraic_int(pairs,lambda_numerator,lambda_denominator)`:
  ≥2 closed paired records {x,y}; positive λ denotes known y-error
  variance / x-error variance. Outputs x/y means and the exact algebraic
  slope representation (offset + sqrt(radicand))/divisor. For centered
  unnormalized sums Sxx,Syy,Sxy, offset=Syy−λSxx,
  radicand=offset²+4λSxy², divisor=2Sxy. The intercept is
  y_mean−slope×x_mean. Zero Sxy refuses (horizontal/vertical/ambiguous
  cases not represented); negative slope supported through signed
  divisor, no forced square-root approximation. Classical Deming
  assumptions of a linear relationship, independent measurement errors
  and fixed known variance ratio are not tested. No p-values.

[Editable eight-operation example](../examples/measurement-wave60/).
