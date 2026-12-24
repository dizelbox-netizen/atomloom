# Distributed consistency diagnostic laboratory

Inspect/edit formula.loom or formula.json and supplied synthetic input.json. Operations are saved-data audits only, no real database/network. The ring reassignment output is explicitly projected into records then counted.

```
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py /absolute/path/to/atomloom
```
`python3 check.py --oracle-only` runs independent references only. See docs/consistency-wave73.md for scope and exact limits.
