# Compare two saved SQLite query-plan descriptions

This example works on already captured, four-column `EXPLAIN QUERY PLAN`
rows, not SQL text, database paths or connections. The saved fictional
fixture was captured from SQLite 3.55.0 in an isolated in-memory database.
The query selects an inventory ID by region, ordered by score. After the
test creates an explicit composite index in that same memory database, the
captured detail changes from `SCAN inventory` and
`USE TEMP B-TREE FOR ORDER BY` to
`SEARCH inventory USING COVERING INDEX region_score_idx (region=?)`.
The fixture records only what that local planner described; it does not
prove a speedup, full scan, index use in another execution, query safety,
or suitability of adding that index elsewhere.

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input.json
```

Both forms implement the same five visible atoms:

1. Project the baseline capture.
2. Project the candidate capture.
3. Select baseline literal `kind` and `detail` fields.
4. Select candidate literal `kind` and `detail` fields.
5. Compare the selected row multisets, preserving duplicate counts.

The full projected captures retain the supplied order, positive integer
node IDs, parent IDs, opaque signed integer `notused` auxiliary field and
unchanged detail text. The new `depth` is the validated parent-chain
depth (root depth zero, parent zero is the sentinel). The new `kind` is
only a literal, case-sensitive prefix label: `SCAN `, `SEARCH `,
`USE TEMP B-TREE `, or `other`. Even `SCAN CONSTANT ROW` is simply a
scan-text label. The atom does not interpret the auxiliary value.

Node IDs and the auxiliary field are intentionally omitted only from
the formula's multiset comparison. SQLite versions and planner changes
can renumber IDs or rephrase descriptions. That comparison is a textual
multiset diff, not plan equivalence, hierarchy equivalence, an execution
order comparison or a regression verdict. Inspect the full projected
captures for their parent structure.

The supported profile requires exactly `id,parent,notused,detail`;
positive distinct int64 IDs, nonnegative int64 parents, a present parent
for nonroots, an acyclic forest, and nonempty UTF-8 detail without NUL.
Rows can arrive before their parents. An empty capture returns an empty
manifest and is not proof that a plan exists or is valid. The limits
are 1,024 rows, 2,048 UTF-8 detail bytes per row, maximum depth 64 and a
1 MiB serialized result. Invalid, conflicting, canceled or oversized
inputs produce no partial projection.

```sh
python3 check.py /absolute/path/to/atomloom --expected-cli-sha256 CLI_SHA256
```

The checker verifies the saved fixture and captures a separate real
synthetic before/after plan in its own SQLite `:memory:` database.
It compares the native result to an independent parent-walk and multiset
oracle. The live SQLite version may return different detail text or
choose another plan; that is reported, not assumed to be a speedup.
No real database is opened, and the AtomLoom formula never executes SQL,
opens a connection, writes to a database or follows diagnostic text as
instructions.
