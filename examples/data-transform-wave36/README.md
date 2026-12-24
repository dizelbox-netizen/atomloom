# Discover empirical keys and inspect a decomposition
```loom
loom 1;
formula design;
input rows: records;
input fields: array;
input left_fields: array;
input right_fields: array;
let keys=records.discover_minimal_keys@1.0.0(rows=$inputs.rows,fields=$inputs.fields);
let relation=records.decompose_binary_relation@1.0.0(rows=$inputs.rows,left_fields=$inputs.left_fields,right_fields=$inputs.right_fields);
output keys=$steps.keys;
output relation=$steps.relation;
```
Edit the field lists and finite relation; compile-text to canonical JSON, inspect and run either DSL. `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA` checks 150 independent exact cases and six refusals in both forms, including exhaustive all-subset closure equivalence for every minimized FD cover. No external data, no empirical schema guarantee.
