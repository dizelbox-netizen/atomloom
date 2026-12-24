# Finite workflow model diagnostics

Inspect or edit each pure stock atom in `formula.loom`; structured sample
inputs in `input.json` define small hypothetical transitions only. The toy
workflow begins at 0, has two possible outcomes under symbol 0, can complete
through state 1→2 or remain trapped at 3. It shows why a declared invariant,
a completion possibility and a unique observed state are different properties.

The independent Python reference produces an escaping edge 0→3, ordered
milestone path 0→1→2, a shortest left-only word [0,1], and a disclosure word
[0,1,1] whose only possible current state is 3. It also checks asymmetric
simulation, tau equivalence [[0,1],[2]], a missing commutation swap,
an inconclusive finite-prefix verdict, indistinguishable fault/fault-free
paths, a Mealy homing word, and the nonblocking counterexample at 3.

```sh
atomloom run-text examples/formal-wave102/formula.loom --input examples/formal-wave102/input.json
atomloom run examples/formal-wave102/formula.json --input examples/formal-wave102/input.json
python3 examples/formal-wave102/check.py --oracle-only
```

To compare both native formats and the 110 generated positive reference cases and 12 native refusal cases,
pass the locally built native CLI path and independently recorded SHA-256 to
`check.py` instead of `--oracle-only`. Source-only preparation is not native
verification. See `docs/formal-wave102.md` for exact contracts and limits.
