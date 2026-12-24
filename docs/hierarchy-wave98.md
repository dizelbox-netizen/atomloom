# Finite hierarchy and tree diagnostics (Wave98)

All eleven algorithms analyze explicit synthetic numeric labels and distance
models. No empirical lineage, biological, causal or forecast claim is made.
The tree input object has exactly `parents` and `labels`, same length. Root
ordinal 0 has parent −1; each other parent is lower than its node ordinal.
For topology operations internal labels are −1; leaves carry each integer
0..leaf_count−1 exactly once; internal nodes have at least two children.
Singleton roots are allowed. The general ordered edit operation has separate
rules below. Children are otherwise unordered. All distances are integer
0..10^9, square, symmetric, diagonal zero and strictly positive off-diagonal.
Matrix operations refuse invalid shape; UPGMA uses dissimilarities without
requiring triangle inequality, NJ requires a metric, four-point audits it.

| Operation | Exact model and output |
| --- | --- |
| `math.upgma_average_linkage_dendrogram_int` | 1–16 leaves; size-weighted average distance of original leaf pairs, height=distance/2. Select lowest average, then lexicographic active node IDs. Sequential new IDs n onward, merge list ordered by creation, rational reduced strings. |
| `math.neighbor_joining_distance_tree_int` | 2–8 leaves; metric, exact rational Q minimization and standard limb/reduced-distance formula, lex small active pair. Negative limb or intermediate distance refuses, zero length allowed. Final remaining edge; unrooted edges sorted by endpoint, new IDs sequential. Not guaranteed to recover a true tree for noisy distances. |
| `math.additive_tree_metric_four_point_audit_int` | 1–16 leaves. First triangle violation in lex unordered endpoint pair then intermediate vertex; else first lex quartet whose two largest pair sums differ. Returns witness and sorted sums for quartet. Passing means finite supplied metric satisfies four-point criterion (nonnegative edge tree representation, not empirical provenance). |
| `metrics.dendrogram_cophenetic_distortion_int` | 1–16 leaves, ≤31 nodes; integer node heights 0..10^9, leaves zero, parent height ≥ child. Leaf-pair prediction twice LCA height. Outputs predicted symmetric matrix, exact decimal sum squared errors for unordered distinct pairs, max absolute error. |
| `metrics.rooted_tree_cluster_distance_int` | Two trees of same leaf set, ≤16 leaves/31 nodes. Rooted Robinson–Foulds count of exclusive nontrivial proper descendant clusters; clusters ordered by numeric leaf mask. No normalization. |
| `metrics.unrooted_tree_quartet_agreement_int` | Same bound; ignore root direction and degree-two root by unit edge path distances. Unique minimum of three quartet pair sums defines split; ties unresolved. Counts same/different resolved, both/one unresolved; fewer than four leaves gives all zero. |
| `math.rooted_tree_majority_consensus_clusters_int` | 1–16 supplied rooted trees on same labels. Nontrivial proper clusters present in strictly more than half; return each leaf mask's sorted list and support count. Root/singletons implicit; no empirical confidence. |
| `math.rooted_tree_optimal_state_support_int` | ≤31 nodes/16 leaves, 1–8 states, fixed leaf-state vector by leaf label, explicit directed nonnegative transition-cost matrix (not necessarily symmetric or zero diagonal) ≤10^9. All possible states at internal nodes; minimum total edge cost, decimal count of *all* optimal assignments, and optimal possible states at each node (marginal supports, not independent choices). Bottom-up exact costs/counts then top-down support from tied optimal transitions. Distinct from single minimum witness. Count ≤8^31; leaf constraints always feasible with finite costs. |
| `text.ordered_labeled_tree_edit_distance_int` | 1–12 nodes each, arbitrary signed labels, parent rule as above, unary nodes permitted. Siblings ordered by original ordinal. Unit insert/delete with parent-child promotion, unit relabel, root deletion permitted via intermediate forest. Forest recurrence memo bounded 65536 stored states; no partial result on refusal. |
| `math.rooted_tree_maximum_agreement_leaf_subset_int` | Same topology labels, ≤12 leaves/31 nodes. Enumerate nonempty subsets, restrict both trees, remove empty branches and suppress unary nodes (including root), compare canonical unordered labeled topology. Maximum cardinality then lexicographically smallest leaf list. No heuristic. |
| `math.rooted_binary_tree_reconciliation_int` | Both trees strictly binary internally (single leaf allowed), ≤16 leaves/31 nodes. Supplied map from lineage leaf labels to reference leaf labels (many-to-one allowed). Internal map is LCA of children. Duplication iff a child maps to parent's reference node; loss count on each lineage edge = reference path length minus 1 for speciation, minus 0 for duplication. No unobserved ancestral events above mapped root. Outputs reference node ordinals, duplication node ordinals and counts; an abstract reconciliation accounting convention, not biology. |

All data is bounded; signed arithmetic where used is far below int64 (state
cost ≤30×10^9, integer pair sum ≤2×10^9; cophenetic SSE uses arbitrary precision).
Rational distance arithmetic uses bounded exact fractions; cancellation
checks during input, outer enumeration and final result. Output capped 1MiB.
Small independent references use Lance-Williams average update, independent
NJ normalized row totals, edge-split quartet enumeration, brute state
assignment and ordered ancestor-preserving partial mappings, restricted
cluster sets and explicit ancestor paths for reconciliation.

The example in `examples/hierarchy-wave98` supplies a four-leaf weighted
hierarchy; editable inputs, both formula DSLs and expected result are checked
by the reference. Native checks require a reviewed CLI binary and exact hash.
