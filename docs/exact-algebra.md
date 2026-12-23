# Exact linear algebra and congruences

All six operations are pure and use supplied exact signed int64 inputs.
Rectangular matrices are nonempty arrays of equal-length nonempty rows.
No float rounding, pivot tolerance, inferred units or external actions.
Malformed input/caps/cancellation refuse the full result.

- `math.matrix_determinant_int(matrix)`: square 1–16 order, exact
  rational elimination, decimal integer string determinant (zero if singular).
- `math.matrix_rank_int(matrix)`: 1–16 rows and columns, exact rank over Q.
- `math.solve_linear_system_int(matrix,rhs)`: 1–16 rows/columns, rhs same
  row count. Exact RREF with first available nonzero pivot in row order,
  coefficient columns ascending. Outputs status unique, underdetermined or
  inconsistent; rank and free_columns refer to coefficient matrix, and
  particular is an array of exact reduced rational numerator/denominator
  string objects (free variables set zero), null when inconsistent.
  Does not return a nullspace basis or optimize a solution.
- `math.matrix_multiply_int(left,right)`: each dimension 1–32, common
  inner dimension, exact matrix product as arrays of decimal integer strings.
- `math.chinese_remainder_int(rows)`: 1–64 closed {remainder,modulus}
  signed int64 rows with positive moduli; signed remainder normalized.
  Generalized CRT including noncoprime moduli. Returns consistent,
  remainder and modulus as decimal strings, 0≤remainder<modulus=lcm of
  input moduli; both null when inconsistent. All rows validated before
  processing; no modular inverse prerequisite or assumption of coprimality.
- `math.interpolate_polynomial_int(points,queries)`: 1–32 closed {x,y}
  int64 points with unique x, 1–64 int64 query values (repeated allowed).
  Lagrange evaluation of the unique degree-at-most-n−1 interpolating
  polynomial; returns ordinal and exact rational value in query order.
  Extrapolation is arithmetic only, no model suitability or future
  prediction claim.
