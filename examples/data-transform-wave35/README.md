# Analyze supplied numeric bounds without narrowing uncertainty
```loom
loom 1;
formula compare;
input rows: records;
let ranks=records.group_interval_rank_bounds_int@1.0.0(rows=$inputs.rows);
let pairs=records.group_interval_dominance_pairs_int@1.0.0(rows=$inputs.rows);
output ranks=$steps.ranks;
output pairs=$steps.pairs;
```
Input `{"rows":[{"key":"cohort","lower":10,"upper":15},{"key":"cohort","lower":14,"upper":20}]}` yields possible ranks 1–2 for each; neither is definitely greater. Edit both steps, compile-text to JSON, inspect/run either DSL. `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA` checks 150 independent cases and 6 refusals in both forms. No claim of actual price/profit/uncertainty accuracy.
