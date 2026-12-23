# Multi-source weighted evidence and quality profiles

The six editable formulas and independent synthetic oracles are in
`check.py`; run `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.

```loom
loom 1;
formula source_vote;
input rows:records;
input weights:records;
input min_weight:int64;
let result=records.resolve_weighted_scalar_votes@1.0.0(rows=$inputs.rows,weights=$inputs.weights,min_weight=$inputs.min_weight);
output result=$steps.result;
```

Input `{"rows":[{"key":"house","source":"a","value":null},{"key":"house","source":"b","value":false}],"weights":[{"source":"a","weight":2},{"source":"b","weight":1}],"min_weight":2}`
returns one row with resolved=true, value=null, best_weight=2, observed_weight=3, tied=false. This is a caller-defined weighted choice, not a verified real-world fact.
