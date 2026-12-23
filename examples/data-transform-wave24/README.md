# Field contracts, exact conversions and sparse features

Six editable one-step formulas and independent synthetic oracles are in
`check.py`; run `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.

```loom
loom 1;
formula convert_saved_columns;
input rows:records;
input rules:records;
let result=records.parse_canonical_scalar_columns@1.0.0(rows=$inputs.rows,rules=$inputs.rules);
output result=$steps.result;
```

Input `{"rows":[{"price":"123","active":"true"}],"rules":[{"field":"price","kind":"int64","nullable":false},{"field":"active","kind":"bool","nullable":false}]}`
returns `{"result":[{"price":123,"active":true}]}`. Invalid or noncanonical values are refused rather than silently coerced.
