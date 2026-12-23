# Exact graph optimization

Six explicit synthetic graph models in equivalent editable formulas:

```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py "$(command -v atomloom)"
```

Compare outputs with expected.json. Independent checker enumerates weighted spanning trees and separating two-component forests (a different resistance oracle), all small color assignments, clique and cut membership masks, and directed cycle DFS for each removal subset. True caps and big weights included. See ../../docs/exact-graph-optimization.md.
