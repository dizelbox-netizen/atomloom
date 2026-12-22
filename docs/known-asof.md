# Release-aware keyed joins

`records.join_known_asof_keyed@1.0.0` pairs local typed decisions and
revisioned observations without using a revision before the caller's
declared availability instant.

Inputs are `left:records`, `right:records`, `left_key:string`,
`right_key:string`, `left_decision:string`, `right_observed:string`,
`right_available:string`, and `max_age:int64`. Field names must be
nonempty and distinct within each side. Keys are exact strings or
signed int64 (not coerced). Both clocks and decisions are signed int64
in caller-chosen units; `right_available >= right_observed` and
`max_age >= 0` are required.

A revision is eligible only if its observation and availability ticks
are at or before the decision. Choose the greatest observed tick, then
the greatest available tick for that observation. A late backfill of an
older observation never displaces a newer already-known one. If the
mathematical age from observation exceeds `max_age`, there is no match;
availability is not the age anchor. The inclusive age check never wraps
signed subtraction. Duplicate right key/observed/available tuples are a
conflict even when no left row could select them. Left repeats are
allowed. Output preserves left order and each row is exactly
`{left:<original row>,right:<selected original row or null>}`.

The operation does not mutate input, infer a time zone, or verify the
source timeline. Limits are 4,096 rows per side, combined encoded input
rows and encoded output each at most 1 MiB, field names up to 256 bytes,
string keys up to 1,024 bytes. Sorting plus a sweep bounds work by
O((left+right) log(left+right)) comparisons and linear auxiliary memory.
