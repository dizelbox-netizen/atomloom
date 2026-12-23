# Explicit research features and reference ranks

Six editable one-step formulas and independent synthetic oracles are in
`check.py`; run `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.

```loom
loom 1;
formula reference_rank;
input rows:records;
input field:string;
input reference:object;
let result=records.apply_empirical_cdf_table_int@1.0.0(rows=$inputs.rows,field=$inputs.field,reference=$inputs.reference);
output result=$steps.result;
```

Input `{"rows":[{"x":0}],"field":"x","reference":{"total":3,"bins":[{"value":-1,"count":1},{"value":0,"count":2}]}}`
returns `{"result":[{"ordinal":0,"less":1,"equal":2,"total":3}]}`.
The reference is supplied explicitly and is not fitted from the query.
