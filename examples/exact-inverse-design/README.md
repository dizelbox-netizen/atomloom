# Exact inverse and design example

Run the six visible calls with synthetic data, in either portable or text DSL:

```sh
atomloom run-text formula.loom --input input.json
atomloom run formula.json --input input.json
python3 check.py /path/to/atomloom
```

The independent checker verifies Moore–Penrose identities, monic moment orthogonality, lex enumeration and rank identity, centered Gram–Schmidt projection, and brute force exact-cover subsets. See expected.json for the sample. No real observations, external effects, or empirical claims.
