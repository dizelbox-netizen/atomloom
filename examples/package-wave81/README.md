# Saved package/workflow engineering laboratory

Open/edit formula.loom or equivalent formula.json and structured input.json. Inputs are synthetic package records, declared digests and finite artifact/build manifests. No actual registry/site/account/filesystem or build actions. The dependency resolver output is explicitly projected and audited.

```
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py /absolute/path/to/atomloom
```
`python3 check.py --oracle-only` checks independent reference models and fixture, not native operations. See docs/package-wave81.md for exact constraints.
