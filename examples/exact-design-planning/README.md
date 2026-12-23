# Exact design and planning

Six individually inspectable operations in one editable formula. The generated pairwise design is composed directly into the coverage audit; the other calculations have explicit typed inputs. Synthetic data, no external action.

```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py "$(command -v atomloom)"
```

Compare output values with expected.json. The independent checker constructs literal pair sets, exhaustive determinant and stock-plan oracles on small examples, explicit crossing pairs and finite product distributions; checks actual caps, wide integers and refusals. See ../../docs/exact-design-planning.md for semantics.
