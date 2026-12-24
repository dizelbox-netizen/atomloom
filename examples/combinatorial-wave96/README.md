# Symmetry and combinatorial design lab
Open the editable JSON or text formula and its input JSON in Studio.
Eleven independent transparent operations illustrate exact finite design
counts, permutation symmetry, and constraints on an abstract four-element
resource pool. This is synthetic combinatorial evidence, not a forecast.

The shape [3,2] has 5 standard and 15 semistandard tableaux over three
symbols. The four-position cyclic group has four elements; among binary
colorings with two labels of each color, there are exactly two orbits.
The specified partition matroids share maximum independent set [0,3] and
the weighted first matroid selects [0,2] of weight 4. Edit the inputs and
explicitly preview to see the changed structured outputs.

Both formulas and expected JSON are independently checked by the Python
reference. Run `python3 check.py --oracle-only` for the reference only;
give `check.py` a reviewed AtomLoom CLI path and exact binary SHA-256 for
actual matching results in both DSLs. Native status is established separately.
See `docs/combinatorial-wave96.md` for precise contracts and caps.
