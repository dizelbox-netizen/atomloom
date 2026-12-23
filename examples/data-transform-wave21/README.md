# Keyset pages, postings and grouped patterns

Six editable one-step formulas and independent synthetic oracles are in
`check.py`; run `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.

```loom
loom 1;
formula next_page;
input rows:records;
input key_fields:array;
input key_kinds:array;
input cursor:array;
input limit:int64;
let result=records.select_keyset_page@1.0.0(rows=$inputs.rows,key_fields=$inputs.key_fields,key_kinds=$inputs.key_kinds,cursor=$inputs.cursor,limit=$inputs.limit);
output result=$steps.result;
```

Input `{"rows":[{"id":1},{"id":2},{"id":3}],"key_fields":["id"],"key_kinds":["int64"],"cursor":[1],"limit":1}`
returns `{"result":{"rows":[{"id":2}],"has_more":true,"next_cursor":[2]}}`. This operates on a saved sorted input; it does not issue network requests.
