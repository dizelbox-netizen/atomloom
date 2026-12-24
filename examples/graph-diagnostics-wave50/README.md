# Graph diagnostics, Wave 50 (source draft)

A single editable nine-atom example on caller-supplied synthetic graphs, with
equivalent Text DSL and portable JSON. The inputs are not observations from a
real network. See the [contracts and limits](../../docs/graph-diagnostics-wave50.md).

When a native CLI containing Wave 50 has passed the build gate:

```sh
atomloom run-text formula.loom --input input.json
atomloom run formula.json --input input.json
python3 -B check.py /absolute/path/to/atomloom
```

`check.py` compares both DSLs byte-for-byte and uses independent bounded
enumerative oracles, checking optimal witness validity where solutions tie. It
also tests input permutation invariance, malformed input refusal, cycles where
DAG-only, caps, edge reversal semantics, separate bipartite namespaces, and
18! at the exact cardinality limit, and the difference between direct paths and chains of transitive precedence. These are deterministic graph algorithms,
not execution of the described network/workflow.
