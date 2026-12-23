# Exact sequence, recurrence and partition operations

Pure computations on caller-supplied signed int64 values. Bounded work;
cancellation or malformed input refuses the whole output. Widened integer
quantities are decimal strings and rational coefficients are reduced
numerator/denominator decimal-string objects.

* `math.linear_recurrence_mod_int(initial,coefficients,index,modulus)`:
  equal nonempty arrays 1–16, index≥0, positive modulus. Index zero-based;
  recurrence a_n=c0*a_(n−1)+...+c_(k−1)*a_(n−k). Output a_index reduced
  to [0,modulus) as int64 (including modulus=1). Binary polynomial
  exponentiation modulo characteristic recurrence polynomial; logarithmic
  in index. No inferred recurrence.
* `math.polynomial_gcd_int(left,right)`: coefficient arrays 1–32 ascending
  degree, remove trailing zeros, not both zero. Euclidean GCD over Q[x]
  normalized monic, exact rational coefficient array. Constant gcd is [1].
* `sequence.longest_increasing_subsequence_int(samples)`: 0–4096 values.
  Strict LIS via lower-bound tail updates, retain earlier index for equal
  tail value; choose deterministic ordinal witness, not all optima.
  Output length and ordinals; no subsequence value echo.
* `sequence.global_alignment_int(left,right,insert_cost,delete_cost,substitute_cost)`:
  arrays 0–256, nonnegative int64 costs. Global ordered edit alignment;
  equal values match free, substitution only for unequal values. Exact
  minimum total cost DP, ties favor diagonal then delete then insert.
  Output total_cost decimal string and alignment of closed records kind
  match/substitute/delete/insert, left_ordinal and right_ordinal (null for
  absent side). No biological sequence or semantic similarity claim.
* `optimization.balanced_partition_int(samples)`: 1–24 nonnegative
  int64 values, assign every input exactly once to one of two groups
  (empty allowed), minimize absolute sum difference. Meet-in-the-middle
  exact search; tie smallest numerical left-subset bitmask (ordinal i is
  bit i). Output difference, left_sum, right_sum exact strings and
  ascending left_ordinals/right_ordinals. No monetary inference.
* `sequence.minimum_cyclic_rotation_int(samples)`: 1–2048 signed int64
  values, lexicographically smallest circular rotation by numeric
  comparisons; ties earliest start_ordinal. Output start_ordinal and
  rotation array. No reversal, approximate matching or period inference.
