# Explicit ordinal lineage and reproducible records

Six editable one-step formulas and independent synthetic oracles are in
`check.py`; run `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.

```loom
loom 1;
formula duplicate_keys;
input rows:records;
input fields:array;
let result=records.find_compound_key_collisions@1.0.0(rows=$inputs.rows,fields=$inputs.fields);
output result=$steps.result;
```

Input `{"rows":[{"site":"a","id":1},{"site":"b","id":1},{"site":"a","id":1}],"fields":["site","id"]}`
returns `{"result":[{"key":["a",1],"ordinals":[0,2]}]}`. No rows are changed; these are caller-supplied duplicate-key witnesses.
