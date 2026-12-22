# Compare and apply record snapshots

The pure `records.snapshot_diff@1.0.0` atom takes `before: records`,
`after: records` and `key: string`. It emits changes only, not a replacement
table. Each entry contains exactly `{id,before,after}`:

- An addition has `before: null` and a full `after` record.
- An update has full records on both sides.
- A removal has a full `before` record and `after: null`.

All IDs must be unique in each snapshot and of one kind: exact int64 or
nonempty string. Equality is structural. Missing fields differ from fields
set to null. Additions and updates follow the order of the newer snapshot;
removals follow the order of the older snapshot. A change in row order
alone is not a change to keyed data.

`records.snapshot_apply@1.0.0` takes `base: records`, `changes: records`
and the same `key`. The current value must exactly match `before`, including
absence for a newly added row. It rejects a stale change set instead of
partially applying it. Existing rows keep their relative order after
updates and removals, and new rows append in change order. This is a
pure transformation of a supplied snapshot; it does not update a
database, acquire a distributed lock or authorize changes to another
system.

```sh
go run ./cmd/atomloom run examples/snapshot-reconciliation/flow.loom.json --input examples/snapshot-reconciliation/input.json
go run ./examples snapshot-reconciliation
```

The example keeps an exact maximum int64 ID, distinguishes a removed
field from an explicit null, adds one record and removes one. A stale
base is deliberately checked by the regression suite.


### Compose a change list

The Kirov Studio formula spells out the comparison rather than invoking
`records.snapshot_diff` for the entire operation. `records.align_left_by`
keeps one result per left-hand row in input order, emitting the key as
`id` and attaching the selected row fields (an unmatched lookup is
`null`). The keys must be nonempty strings or int64 values, uniform
across both sides and unique within each side.
`records.where_fields_differ` keeps rows whose two named, present fields
differ in exact structural JSON equality; a present `null` is a value.
Find removed keys separately with `records.difference_by`, attach a
null counterpart, and concatenate the two sets. Both reusable atoms
accept up to 4,096 rows. Aligned values are limited to 1 MiB and the
output labels must be distinct from each other and from `id`.

### Separate completeness from listing status

`records.scoped_presence` compares `before` and `observed` rows by a pair
of string fields (`scope_field` and `key_field`). Supply coverage records
`{"scope":"north","complete":true}` only if the caller can attest that this
scope was fully observed. Missing or incomplete coverage makes absent
rows `unverified`; only a complete scope produces
`not_observed_in_complete_scope`. Positive sightings are `new` or
`observed` even in a partial snapshot. Output is sorted by scope then key.
Duplicate identity pairs within a snapshot and contradictory coverage
records are rejected. The combined row cap is 4,096 and the JSON output
cap is 1 MiB. The operation never deletes rows or infers a sale from a
missing record. See [partial registry example](../examples/scoped-registry-presence/).
