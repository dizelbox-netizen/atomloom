# Exact geometry and finite optimization

Six editable pure atoms with explicit synthetic inputs:

```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py "$(command -v atomloom)"
```

Compare values to expected.json. Independent checker enumerates lattice grid points, finds boundary parameter candidates, constructs convex intersections from edge intersections and contained vertices, evaluates Bernstein basis directly, exhaustively checks small binary merge costs and slices, plus actual caps and refusals. See ../../docs/exact-geometry-optimization.md for exact domains.
