# Parent-linked structured record forests

Six editable one-step formulas and independent synthetic oracles are in
`check.py`; run `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.

```loom
loom 1;
formula tree_totals;
input rows:records;
input amount_field:string;
let result=records.aggregate_record_tree_subtotals_int@1.0.0(rows=$inputs.rows,amount_field=$inputs.amount_field);
output result=$steps.result;
```

Input `{"rows":[{"id":"child","parent":"root","record":{"amount":3}},{"id":"root","parent":null,"record":{"amount":2}}],"amount_field":"amount"}`
returns child subtotal "3", node_count 1; root subtotal "5", node_count 2. The supplied relationship is explicit even when child precedes parent.
