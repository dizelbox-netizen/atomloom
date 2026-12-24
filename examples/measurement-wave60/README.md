# Measurement laboratory

This formula compares a balanced gauge study under crossed and nested
interpretations, propagates a rank-one covariance, classifies guarded
tolerance intervals, calculates moment capability indices and laboratory
dispersion, and describes an exact Deming calibration line. Crossed and
nested are different hypothetical designs, not alternative fits for an
unlabeled real dataset.

The example uses synthetic input, with exact JSON results in expected.json.
The independent Python oracle uses correction-factor sums of squares,
Leibniz determinant minors for small PSD matrices, interval intersection,
and exact Fraction arithmetic. The CLI checker compares raw stdout from
both formula forms and exact typed JSON values; planned native coverage
75 positive cases, 12 whole refusals and the eight-operation fixture.

```sh
python3 -B check.py --oracle-only
python3 -B check.py /absolute/path/to/atomloom EXPECTED_BINARY_SHA256
```

Only the standalone oracle has been executed for this source draft;
native tests and both formula execution forms are pending.
