# Structural crossover example

These two editable stock formulas demonstrate a true multi-atom splice. The
receiver computes `(2*x+3)*3` and an independent `x+8`; the donor has two
branches. The splice replaces `target` with the donor result, binds `u` to
receiver `cross_1` and `v` to `x`. The child computes `(x-1)*(x+4)*3` while
keeping `x+8`. The orphan `obsolete` is removed, shared `cross_1` retained,
`unrelated` excluded, and imported IDs avoid collision with `cross_1`.

Read [the contract](../../docs/structural-crossover.md). To verify with an
independently pinned stock binary, run:

```
python3 -B check.py /absolute/path/to/atomloom EXPECTED_BINARY_SHA256
```

The checker constructs request pins with the actual CLI contract and uses
only disposable local synthetic files. It explicitly runs each formula only
after compile-only preparation, tests exact lineage, three pin refusals and
no-overwrite semantics, then compares 11 inputs with independent arithmetic.
These cases are demonstrations, not performance claims or a statistically
validated holdout. The operation generates one unscored proposal; no tie or
selection occurs until a separate experiment is explicitly requested.
