# Further exact computation primitives

Pure bounded operations. All numeric input elements are exact int64;
widened integer outputs are decimal strings, and exact rational outputs
are reduced numerator / positive denominator decimal-string objects.
Malformed values, cap overflow or cancellation refuse the full result.

- `math.convolve_int(left,right)`: both nonempty arrays 1–512 elements,
  full discrete linear convolution (zero outside each input), output
  length n+m−1 array of decimal integer strings, no circular wrapping.
- `math.polynomial_divmod_int(dividend,divisor)`: 1–64 coefficients per
  polynomial, ascending powers, trailing zeros trimmed, divisor not
  identically zero. Exact division over Q, quotient and remainder arrays
  of rational coefficients; canonical zero is single 0/1; remainder degree
  less than divisor. No integer-only divisibility requirement.
- `math.matrix_inverse_int(matrix)`: square order 1–16, exact Gauss-Jordan
  elimination, invertible bool and inverse rational matrix or null if
  singular. No floating-point tolerance.
- `math.extended_gcd_int(left,right)`: nonnegative gcd and two signed
  Bézout coefficients as decimal strings, satisfying ax+by=gcd(a,b).
  Both zero returns all zero. Coefficients are not promised unique or
  minimal. Handles signed MinInt64 without overflow.
- `optimization.minimum_coin_change_int(denominations,target)`: 1–64
  distinct positive int64 denominations, unlimited copies, target 0–65536.
  Exact nonnegative integer DP. Feasible, minimum_count (null if impossible),
  selection array of {ordinal,count} ascending input ordinal, only nonzero
  counts. At equal optimal count prefer first smaller denomination during
  reconstruction. Target zero uses no coins. No monetary unit inference.
- `optimization.minimax_contiguous_partition_int(samples,partition_count)`:
  1–4096 nonnegative int64 workloads, partition_count 1..n. Exact optimum
  maximum sum among exactly k nonempty contiguous partitions, widened binary
  search with feasible greedy count. Reconstruct longest possible suffix
  fitting optimum while reserving one item per earlier partition.
  Output minimum_max_sum decimal string and partitions with zero-based
  half-open start/end, sum decimal string. No actual scheduling actions
  or claim of independent workloads.
