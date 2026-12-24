# Exact finite machine-learning laboratory

Eleven pure finite fitting or diagnostic operations on caller-supplied
integer data. No model validity, generalization, causal feature
importance, deployment, training-data quality or forecast/profit claim.
Vectors are rectangular signed int64 ticks on a caller-selected common
feature scale. Distances use exact **squared Euclidean** dissimilarity
unless specified. Reduced rational strings use numerator/denominator
(integer has no slash); all products/differences widen before arithmetic.
Bounded inputs, cancellation in parsing/outer loops and before the 1 MiB
whole output cap; no partial outputs.

## Clustering and partition diagnostics

* `ml.deterministic_lloyd_kmeans_int(points,seeds,iterations)`: 2–128
  points, 1–8 features; 1–8 unique seed point ordinals (distinct ordinals
  may have equal coordinates); 1–32 rounds. Seed order fixes cluster
  ordinal. Assign to nearest center by squared distance, smallest
  cluster ordinal on ties, recompute means; empty clusters keep prior
  centers. Converged only when two consecutive assignment rounds agree.
  If cap reached, returns final assignments and their updated centers
  (not necessarily nearest to those final centers); objective is SSE
  relative to those assigned centers. Includes empty counts, rounds,
  convergence flag. Deterministic local method, not global optimum.
* `ml.exact_kmedoids_squared_int(points,k)`: 1–16 points, 1–8 features,
  1≤k≤min(6,n). Exhaustive subsets of k distinct original point ordinals.
  Objective Σ minimum squared distance to selected medoid. Ties choose
  lexicographically smallest medoid subset; each point assigned to
  smallest chosen medoid ordinal on distance ties (duplicate coordinates
  may make a chosen medoid's cluster empty). Global optimum under
  these exact finite rules, not generalization.
* Cluster diagnostics below accept 2–256 points (≤8 features), one
  signed int64 label per point and at least two nonempty label groups.
  Equal coordinates and singleton clusters permitted.
* `metrics.calinski_harabasz_cluster_scatter_int(points,labels)`:
  within scatter Σ squared distances to cluster centers, between
  scatter Σ cluster_size × squared center distance from global mean.
  Index [between/(k−1)]/[within/(n−k)]; n>k required; zero within
  gives null index (not infinity). No automatic cluster-count choice.
* `metrics.dunn_cluster_index_squared_int(points,labels)`: minimum
  squared intercluster pair distance and maximum squared intracluster
  pair distance (0 if no within pairs); ratio is squared Dunn index.
  Zero within maximum returns null ratio, not infinity.
* `metrics.bcubed_partition_agreement_int(rows)`: 1–2048 closed
  {reference,predicted} int64 label rows, each row one item. Per-item
  precision = size of reference/predicted intersection divided by
  predicted cluster size; recall divides by reference cluster size.
  Output item-mean precision and recall and harmonic mean of those two
  means (not mean per-item F1). No chance adjustment; label values
  are treated independently in the two partitions.
* `metrics.squared_dissimilarity_silhouette_int(points,labels)`:
  each item a=mean within-cluster squared distance excluding itself,
  b=minimum mean squared distance to another cluster (smallest signed
  label on ties), score (b−a)/max(a,b). Singleton own mean and score
  zero by convention; also zero if a=b=0. Outputs per-item a,b, chosen
  other label, score and mean. This is explicitly **squared
  dissimilarity** silhouette, not conventional Euclidean silhouette.

## Finite supervised model fitting

Training rows closed {features,label}; labels signed int64, exact
features rectangular. Stump also requires positive weight.

* `ml.optimal_weighted_gini_stump_int(rows)`: 2–128 rows,
  1–8 features, positive int64 sample weights (zero refuses).
  For every feature and each distinct observed value except maximum,
  split <=value vs >value; both nonempty. Child objective weighted
  Gini 1−Σclass_share² (children weighted by their sample-weight mass).
  Minimize objective, ties smallest feature ordinal then smallest signed
  threshold. Return parent/child impurity, gain, child weights and
  majority class labels (smallest signed label ties). No split
  possible refuses. No pruning, generalization or decision to deploy.
* `ml.bernoulli_naive_bayes_fit_predict_int(training,queries,pseudocount)`:
  1–256 training rows, 1–16 features and 2–16 observed classes;
  1–64 queries matching dimension. Features integer 0/1, not boolean.
  Positive α pseudocount; class prior (n_c+α)/(n+α C), Bernoulli
  feature likelihood (matching_count+α)/(n_c+2α). Multiply likelihoods
  under conditional-independence assumption and normalize class masses;
  predictions choose highest exact posterior, lowest signed label tie.
  No claim of calibrated probabilities or validated independence.
* `ml.equal_prior_linear_discriminant_int(training,queries)`: 1–128
  training rows, 1–6 features, 2–16 observed classes, 1–32 queries.
  Class means, pooled within covariance S=Σ(x−class_mean)(...)ᵀ/(n−C);
  require n−C≥dimension and exact full rank (no ridge or pseudoinverse
  fallback). Exact inverse via linear solves; for equal prior and common
  covariance model choose minimal squared Mahalanobis distance to class
  mean, smallest signed label tie; return all scores, not posterior
  probabilities. Shared Gaussian covariance assumptions not verified.

## Evaluation diagnostics

* `metrics.split_conformal_multiclass_set_int(calibration,probabilities,scale,alpha_numerator,alpha_denominator)`:
  1–1024 closed {probabilities,actual} calibration rows; 2–64 classes
  numbered from 0, all probability vectors nonnegative signed int64
  values summing exactly to positive scale; actual valid class index.
  0<α<1, nonconformity scale−p(actual). Rank ceil((n+1)(1−α));
  kth sorted calibration score, or scale when rank=n+1 (all classes).
  Query set includes all classes with nonconformity≤threshold;
  ties included, returned ascending. A statistical marginal coverage
  guarantee requires exchangeable calibration/query and appropriate
  holdout design, not checked here; no conditional or imminent
  guarantee. May return empty or all-class set.
* `metrics.exact_linear_permutation_feature_importance_int(rows,coefficients,intercept,features)`:
  2–7 closed {features,target} rows, 1–8 integer fixed-model feature
  coefficients and integer intercept, unique selected feature ordinals.
  Baseline prediction intercept+Σbeta_j x_j; for each selected feature
  enumerate all n! permutations of row ordinals (including identity
  and repeated values), change only that column with targets fixed.
  Report mean permuted MSE, baseline MSE, difference and number of
  permutations, in supplied feature order. Signed importance may be
  negative; no model training or causal effect, and correlated
  features/invalid off-manifold combinations can distort interpretation.

[Editable eleven-operation example](../examples/ml-wave70/).
