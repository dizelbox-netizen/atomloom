# Exact research operations, Wave 47

The text formula `formula.loom` and portable `formula.json` each run four
separate, transparent pure research primitives with the supplied synthetic
`input.json`. Output is compared to `expected.json`.

```sh
atomloom run-text formula.loom --input input.json
atomloom run formula.json --input input.json
python3 -B check.py /absolute/path/to/atomloom
```

See [contracts and interpretation limits](../../docs/exact-research-wave47.md).
The independent checker compares both DSL forms byte-for-byte on 51 exact
cases (including signed extremes, maximal valid shapes, negative variance,
perfect interaction and zero Markov steps) and 18 whole refusals, plus one
four-operation bundled fixture. No actual survey data, external computation,
network or simulation is used. No p-value or statistically validated
prediction is produced.
