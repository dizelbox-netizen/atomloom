# Constraint diagnostic laboratory

Inspect and edit `formula.loom` or equivalent `formula.json`; supply structured `input.json`. The 11 logical steps expose Boolean and finite-domain reasoning and explicit arc-consistency output feeding all-different filtering. The domains and clauses are synthetic examples, not data from any real system. No side effects.

Run with a compatible newly built AtomLoom CLI:
```
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py /absolute/path/to/atomloom
```
`python3 check.py --oracle-only` checks reference and fixture without invoking native operations. It cannot validate the draft implementation. See docs/constraint-wave67.md for limits.
