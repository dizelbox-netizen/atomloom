# Compound-key joins on record arrays

Use `records.join_left@1.0.0`, `records.join_inner@1.0.0`,
`records.join_full@1.0.0`, `records.join_semi@1.0.0` and
`records.join_anti@1.0.0` to combine
local record arrays. Each accepts `left: records`, `right: records`,
`left_keys: array` and `right_keys: array`. The lists name one to eight
distinct top-level fields on each side. Match fields by corresponding
position; the two sides need not share field names. Key components must
be strings or exact int64 values. There is no coercion; missing and null
components are invalid.

| Operator | Result |
|---|---|
| Left | Every left row wrapped as `{left,right}`; absent right is null. |
| Full | Every left row and then unmatched right rows, wrapped as `{left,right}`; missing side is null. |
| Inner | Only matching left rows, wrapped as `{left,right}`. |
| Semi | Original left rows that have at least one right match. |
| Anti | Original left rows that have no right match. |

Results follow the left input order and preserve repeated left rows.
Left, inner and full reject a duplicate right key instead of choosing a record
arbitrarily or multiplying matches. Semi and anti only test membership,
so duplicate right keys do not affect their result. These pure operations
allow at most 4,096 rows per side and 1 MiB of serialized input and output
respectively. They do not read from or modify a database.
The [inventory example](../examples/full-inventory-reconcile) keeps
missing and unexpected observations visible on both sides without
interpreting a missing count as zero.

```sh
go run ./cmd/atomloom run examples/composite-record-join/flow.loom.json --input examples/composite-record-join/input.json
go run ./examples composite-record-join
```

The fixture enriches two orders from `north`, leaves the `south` order
unmatched, and keeps the string form of 9223372036854775807 separate from
the integer. The existing single-field `records.join` stays unchanged.

## Predict coverage and expansion without joining

`quality.join_coverage@1.0.0` and `quality.join_expansion@1.0.0` take
`left:records`, `right:records`, `left_keys:array`, and `right_keys:array`.
Pairs match by the position of the field in the key lists; key values
are exact strings or int64 values, never coerced. Both operations return
only aggregate counts, not keys or row payloads.

Coverage reports total rows and rows matched on each side, plus the
numbers of distinct matched, left-only and right-only keys. Expansion
reports the row counts of hypothetical relational inner, left and full
joins and the largest product for a single matched key. A key occurring
three times on the left and twice on the right contributes six inner
rows. Those rows are not allocated. In particular, this estimate does
not imply that the materializing join accepts duplicate right keys.

The [offline example](../examples/join-preflight/flow.loom.json) has two
unmatched keys and predicts 6 inner, 7 left and 8 full rows.
