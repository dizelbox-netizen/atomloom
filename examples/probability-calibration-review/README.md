# Compare saved binary probability forecasts

Two fictional saved forecasts share the same two supplied outcomes (false,
true). At scale 100, the first forecasts 20%, 80%; the second 40%, 60%.
Their ranking is the same (AUC 1/1), but exact sample Brier scores differ
(1/25 and 4/25). Four equal-width reliability bins expose counts, actual
positive fraction and mean forecast probability; empty bins remain null.
The formula has four visible steps, two existing AUC atoms plus two exact
probability-calibration atoms. Edit the input JSON and run again.

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input.json
python3 check.py /absolute/path/to/atomloom --expected-cli-sha256 <trusted-cli-sha256>
```

The checker verifies both formats and native outputs with Python's exact
Fraction arithmetic, including signed MaxInt64 scale, exact bin edges and
empty bins, exact row/bin limits and whole-result refusals. The standalone
calibration atom accepts 8,192 rows, while this composition also invokes
AUC and therefore uses its narrower 1,024-row cap.

Inputs are caller-supplied probabilities and outcomes, not verified live
observations. The example deliberately does not assert better future
performance, statistical significance, calibration validity, or profit.
It neither trains nor evaluates a model outside these records.
