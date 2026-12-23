# Mergeable exact moments and indivisible group planning

Six editable one-step formulas and independent synthetic oracles are in
`check.py`; run `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.

```loom
loom 1;
formula moments;
input rows:records;
let result=records.build_group_moment_states_int@1.0.0(rows=$inputs.rows);
output result=$steps.result;
```

Input `{"rows":[{"key":"a","value":-1},{"key":"a","value":3}]}`
returns `{"result":[{"key":"a","count":2,"sum":"2","sum_squares":"10","min":-1,"max":3}]}`.
Merge states from caller-verified disjoint input batches, then finalize to exact
mean 1/1 and population variance 4/1. No sampling or statistical inference is implied.
