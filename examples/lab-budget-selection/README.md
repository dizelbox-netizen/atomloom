# Select fictional Lab experiments under a compute budget

Each candidate has a caller-assigned integer compute cost and additive
information value. Budget 10. Taking the highest-value individual item A
(cost 6, value 12) then D (cost 4, value 5) gives 17; free E gives 18.
The exact best subset is B+C+E, cost 10, value 19.

The formula visibly:

1. chooses the optimal subset with `optimization.knapsack_01_int`;
2. extracts its selected records with `object.get_records`;
3. counts those records with `records.count`.

All values are synthetic. No experiment is run, expense incurred, or
actual computational cost inferred. This exact profile assumes one
additive budget, independent items and caller-supplied additive values;
it does not model dependencies or interactions.

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input.json
python3 check.py /absolute/path/to/atomloom --expected-cli-sha256 <trusted-cli-sha256>
```

The checker compares both execution formats to an exhaustive subset
oracle (up to 12 items), verifies exact wide sums at the maximal supported
row/capacity bounds, duplicate/Unicode ID handling and whole-result refusals.
Edit capacity or a value in the input and run again.
