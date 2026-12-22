# Check a supplied slot schedule

`graph.check_schedule_int@1.0.0 {nodes:records,edges:records,slots:int64,
intervals:records} → object` checks the caller's proposed schedule, not
whether it matches the library's heuristic. It does not dispatch or
schedule work, reserve slots, read a clock, authorize actions, or issue a
cryptographic proof of execution or optimality.

The checker uses the [planner's bounded graph format](graph-list-schedule.md):
up to 1,024 nodes with strictly positive exact int64 durations, 4,096 distinct
edges, and 1–1,024 identical slots. A plan must contain exactly one assignment
for every node, no extras, as closed rows `{id,slot,start,end}`. IDs are
the declared case-sensitive graph IDs; slots are one-based and in the
supplied range. Times are exact int64 caller ticks, with
`0 <= start < end` and half-open `[start,end)`. Idle gaps and later
starts are permitted. Tick origin for makespan is zero.

Malformed inputs, missing/duplicate/unknown tasks, bad slot labels or a
cyclic graph cause an error with no report. A structurally valid plan gets
one fixed count-only result, even when infeasible:

- `makespan`: the maximum supplied end tick, or zero for empty plans.
- `peak`: the maximum number of active intervals, with all ends at a tick
  processed before starts. A touch is not overlap.
- `duration_mismatches`: number of assignments whose interval length
  differs from the declared duration.
- `precedence_violations`: number of explicit edges whose predecessor
  ends after its successor starts.
- `slot_overlap_pairs`: unordered pairs sharing a slot and overlapping
  in time; may be nonzero even when global peak fits.
- `capacity_exceeded`: whether peak exceeds the supplied slot count.
- `feasible`: all three violation counts are zero and capacity was not
  exceeded.

No IDs, raw rows, input or timestamps other than aggregate makespan are
returned. Different reasons may apply simultaneously. This is a necessary
check for the declared constraints in this model, not evidence that a
project is ready, a real worker is idle, or that a superior plan cannot exist.
