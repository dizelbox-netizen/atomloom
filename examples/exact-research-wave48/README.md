# Exact research tools, Wave 48

`formula.loom` and portable `formula.json` are editable four-step research
formulas using only the four new pure operations. Synthetic `input.json`
has a flat Huber optimum, a missing binary outcome, a rank-deficient design
with estimable/nonestimable contrasts, and unequal cluster partitions.
See `expected.json` and the
[typed contracts and interpretation limits](../../docs/exact-research-wave48.md).

After the native Wave48 registry is built and independently reviewed:

```sh
atomloom run-text formula.loom --input input.json
atomloom run formula.json --input input.json
python3 -B check.py /absolute/path/to/atomloom
```

The source-drafted independent checker is configured for 48 exact cases
and 20 whole refusals in both authored and portable DSL, plus a bundled
four-operation example. It uses Fraction breakpoint roots, exhaustive
small outcome completions, independent Gram–Schmidt exact row span and
algebraic certificate checks, and independent pair enumeration for
clustering agreement. Go tests include exact synthetic fixtures and
already canceled requests. No native build or execution has been
claimed as part of source-only drafting. Synthetic examples do not
establish confidence/significance or deployed performance.
