# Saved registry presence and ranked-list edits

Six editable one-step formulas and independent synthetic oracles are in
`check.py`; run `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.

```loom
loom 1;
formula snapshot_presence;
input keys:array;
input snapshots:records;
input observed:records;
let result=records.materialize_snapshot_presence_int@1.0.0(keys=$inputs.keys,snapshots=$inputs.snapshots,observed=$inputs.observed);
output result=$steps.result;
```

Input `{"keys":["house"],"snapshots":[{"at":0,"complete":true},{"at":1,"complete":false}],"observed":[{"key":"house","at":0}]}`
returns a present row at tick 0 and unknown at tick 1. Unknown is not interpreted as sold or absent.
