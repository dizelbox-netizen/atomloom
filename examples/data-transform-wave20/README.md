# Dictionary fields and saved observation age

Six editable one-step formulas and independent synthetic oracles are in
`check.py`; run `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.

```loom
loom 1;
formula dictionary_values;
input rows:records;
input field:string;
let result=records.pack_dictionary_field@1.0.0(rows=$inputs.rows,field=$inputs.field);
output result=$steps.result;
```

Input `{"rows":[{"v":null},{},{"v":false},{"v":null}],"field":"v"}`
returns `{"result":{"field":"v","dictionary":[null,false],"codes":[0,null,1,0],"rows":[{},{},{},{}]}}`.
The inverse reconstructs the exact decoded rows, including absence versus explicit null.
