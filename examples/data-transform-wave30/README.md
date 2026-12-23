# Exact observed itemset patterns and association

Six editable one-step formulas and independent synthetic oracles are in
`check.py`; run `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.

```loom
loom 1;
formula itemset_support;
input transactions:records;
input max_size:int64;
input min_support:int64;
let result=records.enumerate_frequent_itemsets_int@1.0.0(transactions=$inputs.transactions,max_size=$inputs.max_size,min_support=$inputs.min_support);
output result=$steps.result;
```

Input `{"transactions":[{"items":["a","b"]},{"items":["a"]}],"max_size":2,"min_support":1}`
returns supports a=2, b=1, {a,b}=1. These are exact observed counts, not evidence of causal or predictive relationships.
