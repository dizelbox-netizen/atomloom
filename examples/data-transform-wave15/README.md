# Membership changes and rolling data transformations

The six editable one-step formulas and independent synthetic oracles are in
`check.py`; run `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.

```loom
loom 1;
formula membership_changes;
input before:records;
input after:records;
let result=records.diff_membership_sets@1.0.0(before=$inputs.before,after=$inputs.after);
output result=$steps.result;
```

Input `{"before":[{"key":"house","members":["old"]}],"after":[{"key":"house","members":["new"]}]}`
returns `{"result":[{"key":"house","added":["new"],"removed":["old"]}]}`.
Apply the changes with the second operation and the original base to recreate
canonical membership rows; no persistent writes or source claims.
