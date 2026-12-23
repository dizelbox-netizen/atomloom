# Interval geometry and group transitions

The six editable one-step formulas and independent synthetic oracles are in
`check.py`; run `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.

```loom
loom 1;
formula available_intervals;
input candidates:records;
input blockers:records;
let result=records.subtract_keyed_intervals_int@1.0.0(candidates=$inputs.candidates,blockers=$inputs.blockers);
output result=$steps.result;
```

Input `{"candidates":[{"key":"room","start":0,"end":10}],"blockers":[{"key":"room","start":3,"end":7}]}`
returns `{"result":[{"candidate_ordinal":0,"start":0,"end":3},{"candidate_ordinal":0,"start":7,"end":10}]}`.
Only supplied intervals are considered; nothing is booked or persisted.
