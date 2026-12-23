# Reproducible experiment grids and group splits

Six editable one-step formulas and independent synthetic oracles are in
`check.py`; run `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.

```loom
loom 1;
formula case_grid;
input rows:records;
input cases:array;
input variants:array;
let result=records.materialize_experiment_grid_int@1.0.0(rows=$inputs.rows,cases=$inputs.cases,variants=$inputs.variants);
output result=$steps.result;
```

Input `{"rows":[{"case":"a","variant":"first","score":42}],"cases":["a"],"variants":["first","second"]}`
returns case a / first present score 42, and case a / second absent score null. Missing data is not silently replaced or scored.
