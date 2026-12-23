# Exact combinatorics and planning

The six editable operations consume synthetic typed input and expose deterministic mathematical results.

```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py "$(command -v atomloom)"
```

Compare outputs to expected.json. Independent checker enumerates small partitions and distinct permutations, directly tests all small congruence representatives, exhaustively evaluates tree membership masks and group option tuples, and uses the Euler pentagonal recurrence for the partition cap. See ../../docs/exact-combinatorial-planning.md.
