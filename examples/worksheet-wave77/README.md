# Saved worksheet computation lab

Open/edit formula.loom or equivalent formula.json and structured input.json. These are synthetic cell records, not spreadsheet files. The exact limited A1 formula engine has explicit input/output, dependency and layout audits. Values are projected through a typed getter and counted.

```
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py /absolute/path/to/atomloom
```
`python3 check.py --oracle-only` checks independent references and fixture only. See docs/worksheet-wave77.md for exact supported grammar and constraints.
