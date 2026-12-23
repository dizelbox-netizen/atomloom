# Exact discrete transforms

Six new pure mathematical atom contracts in an editable formula: the two forward transforms feed their exact decimal-string outputs directly into inverse calls to demonstrate reversible composition.

```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py "$(command -v atomloom)"
```

Compare outputs to expected.json. Independent checker explicitly sums subsets and positive divisors, verifies Chebyshev identities at distinct rational points, computes determinant minors directly, enumerates all small finite-field solutions and rank from column-span cardinality, and checks finite differences by binomial formula plus independent Lagrange extrapolation. Actual caps and refusal cases included. See ../../docs/exact-discrete-transforms.md.
