# Explicit interval memberships and state machines

Six editable one-step formulas and independent synthetic oracles are in
`check.py`; run `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.

```loom
loom 1;
formula timeline_join;
input left:records;
input right:records;
let result=records.full_join_keyed_interval_timelines_int@1.0.0(left=$inputs.left,right=$inputs.right);
output result=$steps.result;
```

Input `{"left":[{"key":"a","start":0,"end":2}],"right":[{"key":"a","start":1,"end":3}]}`
returns slices [0,1) left only, [1,2) both, [2,3) right only with original ordinals/null for missing sides. No actual scheduling occurs.
