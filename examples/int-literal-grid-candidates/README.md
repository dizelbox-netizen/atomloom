# Unscored two-axis calibration candidates

Three ordinary integer atoms compute a fictional measurement adjustment:
`result = signal * gain + offset + correction`. The baseline's authored
gain is 2, offset is 0. The request supplies gains 2,3 and offsets -1,1.
Only these two literal slots vary. Four formula documents are compiled
without executing any handler or reading any examples.

```sh
atomloom int-literal-grid-candidates base.json --expect-base BASE_SHA256 --request request.json --expect-request REQUEST_SHA256
python3 check.py /absolute/path/to/atomloom --expected-cli-sha256 TRUSTED_BINARY_SHA
```

The separate explicit experiment command evaluates the four exact pinned
candidate formulas. With signal zero, both gain hypotheses with offset 1
tie on distinct correction inputs; no artifact. Contrasting labels choose
gain 3 and offset 1 on the supplied validation cases only. Separately
committed holdout cases verify exact MaxInt64 and MinInt64 results.
This is a synthetic arithmetic demonstration, not a prediction,
trading strategy, performance claim or automated promotion.
