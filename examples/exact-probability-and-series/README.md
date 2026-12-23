# Exact probability and series formula

Six independently editable pure atoms for distinct numerical questions. The sample inputs are deliberately small and synthetic. Read the contracts in ../../docs/exact-probability-series.md.

```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py "$(command -v atomloom)"
```

Compare both formula outputs with expected.json; the checker independently enumerates small Bernoulli outcomes, uniformly sampled subsets and complete Markov paths, computes local centered regression moments, and scans below-peak blocks. It also checks exact native caps and whole refusals. This example does not forecast events or invoke a trading service.
