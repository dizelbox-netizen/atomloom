# Transparent numeric stream and row-contract formulas
Run the independent synthetic oracle `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA`; it generates one editable text formula per operation, compiles to JSON DSL, compares both native executions against 150 independent cases and six refusals. No external requests.
For example:
```loom
loom 1;
formula sample;
input rows: records;
let encoded = records.encode_grouped_integer_deltas_int@1.0.0(rows=$inputs.rows);
let restored = records.decode_grouped_integer_deltas_int@1.0.0(rows=$steps.encoded);
output restored=$steps.restored;
```
Input `{"rows":[{"key":"a","value":-9223372036854775808},{"key":"a","value":9223372036854775807}]}` round-trips without narrowing the intermediate difference. Edit either step or export canonical JSON with `atomloom compile-text sample.loom`. See docs/record-joins.md for constraints.
