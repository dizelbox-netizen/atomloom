# Exact algebra analysis

Six individually editable mathematical operations with explicit synthetic inputs:

```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py "$(command -v atomloom)"
```

Compare outputs to expected.json. The independent checker constructs factored polynomials with known distinct roots and recurrence-free integrals, checks characteristic polynomials by direct determinant evaluations, nullspace using minors and direct basis equations, LDLᵀ using leading minors and matrix reconstruction, and least squares via Cramer's rule. Exact caps and refusals included. See ../../docs/exact-algebra-analysis.md.
