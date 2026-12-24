# Finite test and conformance laboratory

Open/edit formula.loom or equivalent formula.json. Inputs are fictional finite configuration rows, Boolean truth tables and deterministic Mealy state/output tables. No actual applications or tests are executed. Selected minimum test indices are projected and audited as a separate explicit step.

```
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py /absolute/path/to/atomloom
```
`python3 check.py --oracle-only` runs independent references only. See docs/test-engineering-wave83.md for exact assumptions.
