# Exact spatial research and point-process diagnostics

Eight pure operations for supplied planar measurements, adjacency weights
and observation windows. Coordinates are signed integer ticks in a common
planar coordinate system; these operations do not project latitude/longitude,
compute geodesic areas, discover valid neighborhoods or infer statistical
significance. All arithmetic widens before subtraction, multiplication and
aggregation; output rational strings are reduced (integers have no slash).
No geographic, causal, normality, stationarity or independence claim.
Cancellation checks during parsing, bounded enumeration and before the
size-capped (1 MiB) whole result. No partial outputs.

## Weighted spatial neighborhood diagnostics

The first three operations share 2–256 array entries and 1–2048 unique
undirected, non-self edges, closed {from,to,weight} int64 records with
0≤from<to<n and strictly positive weight. A supplied edge is interpreted
symmetrically; no automatic neighbor search or row normalization.

* `metrics.local_moran_contributions_int(values,edges)` emits each original
  ordinal, centered value z_i=x_i−mean(x), weighted lag Σ_j w_ij z_j,
  sum of incident weights, and local Moran I_i=z_i×lag_i/m₂,
  m₂=Σ_i z_i²/n. Constant values refuse (zero denominator).
  Isolated nodes have lag, weight sum and contribution zero. This is
  a decomposition into local raw-weight scores, not global normalization
  or significant cluster/outlier labels.
* `metrics.geary_spatial_autocorrelation_int(values,edges)` returns Geary C
  and undirected weight sum: (n−1) Σ_{i<j} w_ij(x_i−x_j)² /
  (2 Σ_{i<j}w_ij Σ_i z_i²). Constant values refuse. No expected-null
  or significance statement.
* `metrics.spatial_binary_join_counts_int(labels,edges)` labels must be
  integer 0/1 (not boolean). Returns unweighted count and sum of weights
  separately for 0–0, mixed, and 1–1 unordered joins. Both labels need
  not occur; no independence or random-labeling inference.

## Observation window and interpolation

Points are closed {x,y} records; valued points/stations are closed
{x,y,value}. Rectangle is closed record {xmin,ymin,xmax,ymax} with strictly
positive extents. Observation membership is geometric half-open on each
axis, xmin≤x<xmax etc (the maximum boundary is excluded).

* `metrics.rectangular_quadrat_dispersion_int(points,rectangle,columns,rows)`:
  1–4096 points, repeated coordinates count as repeated observations;
  1–64 columns and rows, at least two cells total. All points must be
  inside. Equal-width rational boundaries, half-open cells, x increases
  first in row-major order, y increases between rows. Emits counts
  including zeros, Pearson dispersion Σ_i (N_i−N/k)²/(N/k), and
  sample variance-to-mean index Pearson/(k−1). No chi-square p-value or
  valid independent/quadrat sampling claim.
* `metrics.ripley_translation_k_int(points,rectangle,upper_squared)`:
  2–24 distinct points inside rectangle (duplicate coordinates refuse),
  1–16 strictly increasing positive squared radius cutoffs, largest
  strictly below width² and height². For each cumulative inclusive
  cutoff, consider ordered distinct pairs; intersection of window W
  with W shifted by displacement has positive area
  (width−|dx|)(height−|dy|). With A=area(W), report ordered pair count
  and translation-corrected estimate A/[n(n−1)] Σ A/overlap.
  Uses explicit fixed-count n(n−1) normalization, not n².
  No edge correction for nonrectangular windows, stationarity,
  isotropy, complete spatial randomness test or confidence envelope.
* `metrics.planar_inverse_square_interpolation_int(stations,queries)`:
  1–64 valued stations, all station coordinates unique (even equal-valued
  duplicates refuse rather than silently weight); 1–64 queries,
  output in query order. At station coincidence returns its exact value
  and station ordinal; otherwise prediction is Σ value/d² divided by
  Σ 1/d² across all stations, coincidence null. No distance cutoff,
  extrapolation protection or model-validation claim.

## Matrix and directional diagnostics

* `metrics.mantel_label_permutation_exact_int(left,right)`: two same-size
  3–7 square symmetric nonnegative int64 matrices, zero diagonal.
  Off-diagonal zeros permitted; triangle inequality not tested. Pearson
  correlation of upper-triangle vectors, reported as exact square and
  sign (constant vectors refuse). Enumerate every n! permutation of
  the second matrix labels **jointly permuting rows and columns**,
  preserving the distance structure; report absolute-tail count
  including ties and observed identity, total, and exact fraction.
  This is a finite label-relabeling diagnostic, not an inferred p-value.
  A statistical randomization test would require justified exchangeability
  and other assumptions not supplied or checked here.
* `metrics.directional_spatial_semivariogram_int(points,upper_squared,direction,tan_numerator,tan_denominator)`:
  2–256 valued points; 1–32 strictly increasing positive squared cutoffs.
  Nonzero direction {x,y}, nonnegative tangent numerator and positive
  denominator. For noncoincident displacement d and direction v,
  two-sided axial cone admits |cross(d,v)|×den≤|dot(d,v)|×num
  (inclusive); zero numerator selects exactly parallel/antiparallel.
  Eligible pairs then enter first radial bin with distance²≤cutoff:
  (0,b₀], (b₀,b₁], …; each bin reports count and mean squared value
  difference divided by two (empty gives null). Coincident pairs counted
  but excluded (direction undefined), then angular exclusions, then
  radial exclusions, in that priority. No anisotropic model fit or
  valid stationarity assumption.

[Editable eight-operation spatial laboratory](../examples/spatial-wave64/).
