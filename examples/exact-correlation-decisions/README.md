# Exact correlation and decision primitives

Run the equivalent editable six-atom formulas using synthetic typed inputs:

```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py "$(command -v atomloom)"
```

Compare results with expected.json; the independent checker enumerates y permutations, constructs direct residuals and held-out predictions, computes ranks by pair comparisons, and exhaustively searches small label sequences and regret matrices. Exact cap and refusal fixtures are included. See ../../docs/exact-correlation-decisions.md for actual mathematical assumptions and output semantics.
