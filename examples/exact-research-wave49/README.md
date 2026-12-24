# Exact research tools, Wave 49 (source draft)

Run the editable four-step `formula.loom` or the equivalent portable
`formula.json` on the synthetic `input.json` after the Wave49 native
registry has been built and independently reviewed:

```sh
atomloom run-text formula.loom --input input.json
atomloom run formula.json --input input.json
python3 -B check.py /absolute/path/to/atomloom
```

See [contracts and interpretation limits](../../docs/exact-research-wave49.md).
The checker is designed for 48 exact cases and 20 whole refusals in both
DSL formats, plus one bundled sample. It computes independent Fraction
medians, exhaustive small replacement sets, explicit combinations of
whole clusters, and pairwise covariance and variance identities. The
checked synthetic fixtures are not real experiment data. This source draft
has no claimed native build or execution.
