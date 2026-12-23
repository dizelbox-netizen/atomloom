# Explicit entity matching and partition continuity

Six editable one-step formulas and independent synthetic oracles are in
`check.py`; run `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.

```loom
loom 1;
formula candidate_blocks;
input left:records;
input right:records;
input passes:records;
let result=records.generate_compound_block_candidates@1.0.0(left=$inputs.left,right=$inputs.right,passes=$inputs.passes);
output result=$steps.result;
```

Input `{"left":[{"address":"x"},{"address":null}],"right":[{"place":"x"},{"place":null}],"passes":[{"name":"address","left_fields":["address"],"right_fields":["place"]}]}`
returns `{"result":[{"left_ordinal":0,"right_ordinal":0,"passes":["address"]}]}`.
A matching block is merely a candidate for explicit further review, not verified identity.
