# Grouped mergeable histograms and exact rollups

Six editable formulas and independent synthetic oracles are in `check.py`;
run `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.

```loom
loom 1;
formula price_histogram;
input rows:records;
input edges:array;
let result=records.build_group_histogram_states_int@1.0.0(rows=$inputs.rows,edges=$inputs.edges);
output result=$steps.result;
```

Input `{"rows":[{"key":"a","value":-1},{"key":"a","value":0},{"key":"a","value":2}],"edges":[0,2]}`
returns `{"result":{"edges":[0,2],"states":[{"key":"a","counts":[1,1,1],"total":3}]}}`.
Coarsening to edge [2] gives counts [2,1], without interpolation.
