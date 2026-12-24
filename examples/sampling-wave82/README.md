# Sampling and design laboratory

Edit the structured JSON inputs and the 11-step formula. Every step is a genuine stock atom, with explicit typed inputs and structured outputs, not an opaque survey engine. The synthetic fixture shows:

- product-weight inclusion probabilities 5/11, 8/11, 9/11; systematic PPS 1/2, 1/2, 1, with the first pair never co-selected;
- two-stage entire-population total 14, one realized estimate 4, exact design variance 52;
- estimated totals 8 and 24 for separate HH and difference examples;
- calibration weights [2,2,2], corrected randomized-response prevalence 5/6;
- A and c optimal rows [0,2], exact objectives 3 and 1, LHS discrepancy squared 1/48 and balanced strength-2 array.

With the stock CLI built from the containing source, manually use:
```sh
atomloom run examples/sampling-wave82/formula.json --input examples/sampling-wave82/input.json
atomloom run-text examples/sampling-wave82/formula.loom --input examples/sampling-wave82/input.json
python3 examples/sampling-wave82/check.py /absolute/path/to/atomloom <sha256>
```
Open the formula in Studio to inspect each independent branch and output. No actual survey, experiment, data collection, real-world actions or inference occurs. See [contracts and assumptions](../../docs/sampling-wave82.md).
