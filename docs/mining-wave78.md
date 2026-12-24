# Exact finite pattern and knowledge discovery

Eleven pure finite data-mining operations on supplied synthetic or saved
records. They expose reproducible finite patterns, not population
inference, causal relationships, anomaly significance, future predictions,
training guarantees or automatic decisions. Signed integer data, exact
widened distances/products, reduced rational strings (integers without
slash). Bounded search/outputs, cancellation in parsing and outer search
loops and before the 1 MiB whole-result cap; no partial outputs.

## Formal binary contexts

Both operations accept attribute_count 1–10 and 0–64 object rows, each
an array of unique attribute ordinals 0…attribute_count−1. Repeated
object rows are distinct observations with original ordinals. Intent
closure of attribute subset S is intersection of all object attribute
sets containing S; empty extent closes to all attributes. Order:
increasing cardinality, then numeric bitmask (attribute 0 least
significant bit).

* `mining.formal_concept_lattice_int(attribute_count,objects)`: enumerate
  closed attribute subsets (=intents), each with ordinal and exact
  extent of original object ordinals. Emit Hasse covers directed from
  smaller intent to larger intent (reverse of usual extent-inclusion
  order). Edge iff strict inclusion and no closed intermediate intent.
  No objects yields one concept with full intent and empty extent.
* `mining.canonical_pseudo_intent_basis_int(attribute_count,objects)`:
  exact Duquenne–Guigues stem basis for this finite context: nonclosed
  P is pseudo-intent iff for every strictly contained earlier
  pseudo-intent Q, closure(Q)⊆P. Emit implication P→closure(P)\P
  in above order. Empty premise possible. Implications reproduce this
  supplied finite context's closure, not universal schema or causal
  rules; no generalization to new records.

## Sequence pattern discovery

Alphabet_size 1–6, integer ordinal tokens, 1–32 sequences each length
0–32, maximum_length 1–4. Output patterns length then lexicographic,
support counts distinct input sequence ordinals (not occurrences),
sequences retained including empties. No crossing sequence boundaries.

* `mining.frequent_gapped_subsequences_int(alphabet_size,sequences,minimum_support,maximum_length,maximum_gap)`:
  enumerate all words up to maximum length; support if at least one
  ordered embedding into sequence, each adjacent selected index
  difference ≤maximum_gap+1 (0–31 skipped tokens allowed).
  minimum_support 1…number of sequences. Repeated tokens allowed.
* `mining.minimal_absent_token_words_int(alphabet_size,sequences,maximum_length)`:
  enumerate absent contiguous words whose proper contiguous factors
  all occur (equivalently longest proper prefix/suffix occur).
  Empty word is considered present; if all sequences empty, exactly
  singleton alphabet tokens are absent-minimal. No negative evidence
  outside supplied strings.
* `mining.maximal_equal_support_contiguous_motifs_int(alphabet_size,sequences,minimum_support,maximum_length)`:
  contiguous motifs with count of supporting sequences ≥minimum_support
  (2…number of sequences) and no one-token left/right extension having
  identical supporting sequence set. Check length maximum_length+1
  extensions too, so bound does not manufacture maximality.
  This is maximal **at equal support**, not globally longest motifs
  and not maximal under lower support.

## Categorical contrast and density

* `mining.categorical_subgroup_wracc_int(rows,minimum_support,maximum_terms,limit)`:
  1–128 closed {features,positive} rows, rectangular signed int64
  categorical feature vectors dimension 1–8 (≤8 observed values per
  feature), positive boolean. Enumerate nonempty conjunctions of at
  most maximum_terms distinct feature equalities (1–3, and no
  greater than actual feature dimension), at least minimum_support
  1…n. Weighted relative accuracy WRAcc = (subgroup_positive*n −
  subgroup_size*overall_positive)/n². Rank descending exact WRAcc
  then increasing term count, then lexicographic feature ordinal/value;
  return first limit (1–128), including nonpositive scores if selected.
  No inference or multiple-testing significance; caller-selected
  result limit is deliberate ranking, not search truncation.
* `mining.minimal_empirical_distinguishing_sets_int(query,contrast)`:
  query 1–12 signed integer features, 0–128 equal-length contrast
  vectors. Find every inclusion-minimal feature subset on which
  query disagrees with every contrast row in at least one feature.
  Order cardinality then numeric bitmask. Empty contrast yields one
  empty subset; identical contrast makes no subset possible.
  Exact empirical distinction, not explanation of unseen cases.
* `mining.dbscan_core_border_components_int(points,radius_squared,minimum_points)`:
  1–128 points, 1–8 dimensions, signed int64 coordinates on caller's
  common scale; nonnegative squared Euclidean radius, inclusive
  neighbors including self; minimum_points 1…n. Core components via
  core-only radius graph, component ID smallest core ordinal.
  Each point reports neighbor count and kind: core, unique border,
  ambiguous_border (adjacent to multiple core components, **no forced
  assignment**), or noise (none). Duplicate coordinates remain distinct
  observations. Not a selected optimal radius or anomaly inference.
* `mining.local_outlier_factor_squared_dissimilarity_int(points,k)`:
  2–128 points, 1–8 dimensions, distinct coordinates required (duplicates
  refuse); 1≤k<n. Exact squared Euclidean neighbor dissimilarity,
  kth distance excludes self; all distance ties at boundary included.
  Reachability(p,o)=max(k-distance(o),distance_squared(p,o)).
  Local reachability density = neighbor count / sum reachability;
  zero denominator refuses. LOF=mean neighbor density / own density.
  Report ordinal, squared k-distance, neighbor ordinals, exact density
  and ratio. **Squared-dissimilarity** variant, not conventional
  Euclidean LOF; no anomaly cutoff or p-value.

## Graph and geometry pattern diagnostics

* `mining.induced_undirected_four_graphlet_census_int(node_count,edges)`:
  4–16 nodes, unordered simple graph edge records {from,to} with
  from<to, unique, no loops or weights (0–120 edges).
  For every four-node subset take its induced graph; canonical
  six-bit integer code is minimum under all 24 permutations, bits in
  lexicographic position-pair order (0,1),(0,2),(0,3),(1,2),(1,3),(2,3)
  starting least significant. Report observed codes ascending and
  counts (including disconnected graphlets); sum C(n,4).
  No graphlet enrichment or graph-distribution inference.
* `mining.planar_closed_halfspace_depth_int(points,queries)`:
  1–64 supplied planar two-dimensional signed integer points,
  1–32 queries. Tukey halfspace depth = minimum number of points
  in any closed halfplane containing query, divided by n; it suffices
  to move boundary through query. Count every coincident point in
  all halfplanes. Enumerate orientations on both infinitesimal sides
  of every noncoincident point-direction perpendicular boundary using
  cross product and exact dot-product tie sign; every generic angular
  sector represented, boundary-aligned closed halfplanes cannot have
  lower count than adjacent generic orientation. Return exact count,
  coincident count and fraction. No geodesic geometry, outlier
  classification or population-depth inference.

[Editable eleven-operation data-mining laboratory](../examples/mining-wave78/).
