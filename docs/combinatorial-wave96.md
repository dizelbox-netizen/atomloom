# Finite symmetry and combinatorial design (Wave 96)

These eleven pure operations analyze supplied finite combinatorial models. No
randomness, external observations or real-world optimization outcome is
implied. The editable example is in `examples/combinatorial-wave96`. All
indices are zero based, and explicit integer values are exact.

| Operation | Model, result and boundary |
| --- | --- |
| `math.standard_young_tableau_count_int` | Nonincreasing positive row lengths, at most 32 rows and 64 cells; empty partition allowed. Returns cells, decimal count and hook product via factorial divided by hook product. Rows and columns strictly increase. |
| `math.semistandard_young_tableau_count_int` | Same shape; alphabet size 0–64. Weak rows, strict columns; hook-content product divided by hook product. Fewer symbols than rows gives zero, empty shape gives one. |
| `math.robinson_schensted_permutation_tableaux_int` | Exact permutation of 0..n−1, n≤128 including empty; row insertion bumps the first strictly larger value; recording tableau uses insertion ordinals. Returns insertion, recording and shape; no arbitrary repeated values. |
| `math.multiset_inversion_distribution_int` | Up to 12 signed integers. Distinct words arising from multiset; coefficient k counts words with k strict inversions. Count DP removes first symbol and shifts by smaller remaining multiplicity. Empty gives [1]; max total 12!, fits signed int64. |
| `math.forbidden_board_rook_polynomial_int` | Rectangular nonempty 1..12 by 1..12 binary board; ones identify forbidden positions to place nonattacking rooks. Coefficient k counts k-rook placements, including zero terms through min(rows,cols). Subset DP tracks used columns; total bounded by 13×12!×2^12 well below signed int64. |
| `math.generated_permutation_group_orbits_int` | Degree 1–8, ≤8 distinct exact permutation generators, closure cap 2048 elements; empty generator list is identity group. Returns group order and point orbit partition sorted within each orbit and by least member. |
| `math.generated_permutation_group_cycle_index_int` | Same complete finite closure, count of elements per ascending cycle-length multiset, lexicographic term order. Terms are unnormalized integer multiplicities; divide by group order for cycle-index coefficients. |
| `math.fixed_content_coloring_orbits_int` | Same group; 1–8 labeled colors with nonnegative counts summing to degree. Exact Burnside fixed-color assignment count over cycles and group, fixed_sum and orbit count; colors of equal inventory remain distinct labels. |
| `math.matroid_base_family_axiom_rank_int` | Ground size 0–10; 1–252 distinct bases, equal cardinality, strictly increasing indices in range. Empty basis valid only as rank-zero family. Malformed input refuses; well-formed axiom failure returns valid=false and first exchange witness by numeric mask, then removed index. Valid returns rank and rank_by_mask for every increasing numeric subset mask; bit i represents element i. |
| `optimization.matroid_maximum_weight_basis_int` | Same verified matroid; one signed weight per element. Greedy traverses descending weight then ascending index, adds iff independent. Maximizes basis weight (not arbitrary independent set); negative weights may be included. Exact decimal weight, sorted basis. |
| `optimization.matroid_maximum_common_independent_set_int` | Two verified matroids on same ground, rank may differ. Exhaustively checks all subset masks ≤1024; selects maximum cardinality, then lexicographically smallest ascending member list. Returns sorted elements/cardinality, not weighted optimization. |

Every operation returns a bounded object; context is checked at input,
substantial enumeration outer boundaries and final result. Group closure
and all matroid checks are complete within the stated limits, never return
partial output on a cap violation. Exact integer counts for group coloring fit
2048×8!, and rook/inversion coefficients fit signed int64; tableau products
use bounded arbitrary precision integers, greedy weight uses arbitrary
precision to preserve signed extreme sums. The separate independent Python
reference enumerates small tableaux and words, inverse RSK pairs, rook
placements, right generated closure, labeled colorings, and base subsets.
Use `check.py --oracle-only` to verify the finite fixture/reference calculations
without native execution, or supply a reviewed CLI path and exact SHA for
the dual-DSL checks.
