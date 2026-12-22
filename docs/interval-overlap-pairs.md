# Enumerate all cross-source interval overlaps

`time.pair_all_interval_overlaps@1.0.0` compares two explicit record arrays
`left` and `right`. Each row is exactly `{id,start,end}`, with a unique
nonempty string ID within its side (up to 64 bytes), int64 boundaries and
`start < end`. Both arrays must be ordered by nondecreasing start; ties
preserve input order. The two inputs may separately have nested or overlapping
intervals. This atom does not merge, normalize, shift or pad them.

Each positive overlap yields `{left_id,right_id,start,end,duration}`,
in left input order then right input order. Boundaries are half-open and
touching produces no row. Duration is the exact difference in the caller's
own units, not necessarily seconds. A duration outside signed int64 rejects
the whole invocation, with no partial result. Identical IDs on opposite
sides are allowed and reported in separate fields. No sorting or treatment
of time zones, availability or calendar rules is inferred.

The operation accepts at most 256 intervals per side and emits at most
4,096 pairs and 1 MiB of encoded records. It is local and pure.
`time.pair_interval_overlaps` remains the separate sweep for two internally
nonoverlapping inputs, with its original input and output contracts.
