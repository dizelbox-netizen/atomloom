# Exact probability and matching

Run equivalent editable six-atom formulas with explicit synthetic inputs:

```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py "$(command -v atomloom)"
```

Compare outputs with expected.json. Independent checker uses enumeration of category sequences, beta-binomial combinatorial identities, triangular-chain direct expectations, Markov chain tree theorem enumeration, exhaustive small matching assignments and domination masks, plus actual caps and refusals. See ../../docs/exact-probability-matching.md for model assumptions.
