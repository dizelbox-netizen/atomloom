# Inspect exact field edits between local snapshots

`records.snapshot_field_changes@1.0.0` accepts `changes:records` from
`records.snapshot_diff` and `fields:array` of explicit top-level field names.
For each matched record with both before and after present, it returns only
changed requested fields in input-change order, then requested-field order:

```json
{"id":"A","field":"note","kind":"added","before_present":false,"before":null,"after_present":true,"after":null}
```

`added` means the field was missing and became present; `removed` is the
reverse; `changed` means both exist with different values. Presence, not the
JSON value alone, distinguishes missing from explicit null. Exact structural
equality follows `records.snapshot_diff` on engine-normalized typed JSON:
object member order does not matter, array order does, and no coercion or
numeric approximation is used. Values are detached.

Each change is exactly `{id,before,after}`, with unique homogeneous nonempty
string or signed int64 identifiers, object-or-null sides and at least one
object. Identical object pairs are invalid for this change input. The
operation trusts the supplied change IDs; no key is inferred, so use
`snapshot_diff` on appropriately keyed records first. All changes are checked,
including unmatched records and changes with no selected field.
Row-only additions and departures do not belong in this field report:
nothing classifies sale, deletion, coverage or reappearance. The operation
never fetches or writes any data.

Limits: 1–32 distinct requested names, 256 UTF-8 bytes per name/string ID,
8,192 changes, and 1 MiB of encoded changes. Output at most 8,192 cells and
1 MiB encoded. Any malformed input, cancellation, or exceeded ceiling fails
without a partial result. Ordinary program/runtime budget may be lower.
