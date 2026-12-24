# Compare group means on supplied common stratum weights
```loom
loom 1;
formula standardized;
input rows: records;
input target: records;
let result=records.standardize_stratum_group_means_int@1.0.0(rows=$inputs.rows,target=$inputs.target);
output result=$steps.result;
```
Provide rows with group,stratum,value and target with stratum,population. Missing target strata result in null mean and explicit missing keys, rather than invented data. Edit the formula and compile-text to JSON, inspect/run either DSL. `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA` tests 150 independent exact cases and six refusals, checking decomposition identity and exact calibrated target totals. Only synthetic data supplied.
