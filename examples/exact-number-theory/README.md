# Exact integer primitives in one editable formula

The six steps consume explicit typed inputs and expose separate outputs. They are independent, pure, and deterministic. Edit integer coefficients, rational values, root degree, or rectangle bounds in the JSON input. No live external effect.

From this directory, use the built AtomLoom CLI:

```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py "$(command -v atomloom)"
```

Each run should match the JSON values in expected.json. The checker independently tests polynomial-ring powers, tiny Sylvester determinants by permutation expansion, constructed factor multiplicities, integer root inequalities, signed fraction reconstruction, exhaustive small rectangle counts, and full-width boundaries. See the exact contracts in docs/exact-number-theory.md.
