# Nested record normalization and collection transforms

Six editable formulas and independent synthetic oracles are in `check.py`;
run `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.

```loom
loom 1;
formula nested_columns;
input rows:records;
input columns:records;
let result=records.extract_nested_object_columns@1.0.0(rows=$inputs.rows,columns=$inputs.columns);
output result=$steps.result;
```

Input `{"rows":[{"a":{"b":null,"c":false}},{}],"columns":[{"name":"b","path":["a","b"]}]}`
returns residuals with extracted explicit null versus absent cell; the inverse restores both original decoded objects. Object ancestors are preserved.
