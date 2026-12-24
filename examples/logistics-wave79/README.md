# Finite logistics research lab

Open/edit formula.loom or equivalent formula.json. Inputs are synthetic quantities/constraints and cost matrices, not real orders, routes or accounts. All operations are mathematical model outputs only. Cutting-stock rows are explicitly projected and counted.

```
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py /absolute/path/to/atomloom
```
`python3 check.py --oracle-only` executes independent references only. See docs/logistics-wave79.md for exact bounds and assumptions.
