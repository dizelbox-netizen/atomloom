# Exact interval sets

Each row is exactly `{start: int64, end: int64}` with `start < end`
and represents the half-open range `[start,end)`. The library does not
assign units or a time zone. Use the same coordinate system and unit
on both sides (for example, epoch milliseconds). Adjacent ranges share
no covered values, but can be merged when representing a set.

| Atom | Arguments | Returns |
|---|---|---|
| `time.interval_union@1.0.0` | `intervals: records` | Normalized coverage. |
| `time.interval_intersection@1.0.0` | `left: records`, `right: records` | Coverage present on both sides. |
| `time.interval_subtract@1.0.0` | `base: records`, `remove: records` | Parts of the base not covered by remove. |

Inputs may be overlapping or unsorted; results are sorted and disjoint
with touching neighbors coalesced. No arithmetic on endpoints is needed,
so the bounds of signed int64 remain exact. There is no calendar, clock,
scheduler or I/O. There are at most 4,096 rows per input and 8,192 output
ranges. Empty sets are valid.

```sh
go run ./examples interval-coverage
```

## Preserve overlap multiplicity and idle gaps

`time.overlap_profile@1.0.0` takes `period: object` and
`intervals: records`, using exact half-open `{start,end}` coordinates.
Intervals are clipped to the supplied period. Output records
`{start,end,active}` cover the period, including intervals with zero
active sources. Duplicate and overlapping inputs each contribute to
the count; adjacent segments with equal count coalesce.

`time.interval_coverage@1.0.0` uses the same inputs but returns
`{span,covered,uncovered,peak_active}`. Covered duration counts the
union once, whereas peak includes multiplicity. The profile supports
the full signed int64 endpoint range; a summary whose duration cannot
fit int64 fails. No time zone, units, or external calendar is inferred.

```sh
go run ./examples availability-overlap
```

## Weighted capacity

`time.weighted_overlap_profile` takes a window (start, end) and demands (start, end, units), using exact signed int64 endpoints and nonnegative units. It clips to the half-open window, sums simultaneous demand, includes zero gaps and coalesces equal adjacent values. `time.capacity_violations` also takes capacity and returns only segments with strictly greater demand, with capacity and excess included. Profiles over 4,096 input demands or 8,193 output segments are rejected; an unrepresentable simultaneous sum is never rounded.

The weighted-capacity example demonstrates clipping, a zero gap, the equality boundary, and an overload of 3 units during [2, 3). These atoms report data and never dispatch work.

## Categorical state histories

The `state` atoms take `start`, `end`, the `initial` state immediately
before the window, and records containing `time` and `state`. Valid records
sort by exact timestamp; duplicate timestamps are ambiguous and fail closed,
even outside the window. Events at the inclusive start apply first; events
at the exclusive end are ignored. Repeating the current state is a no-op.

- `state.segments` emits maximal half-open spans.
- `state.dwell_durations` totals durations by state, ordered by first appearance
  in a positive span. Per-state totals that do not fit int64 fail without rounding.
- `state.transition_violations` reports edges absent from the explicit
  `allowed` records (`from`, `to`). It reports, but does not block or rewrite
  what actually happened.

The `state-transition-audit` fixture reports idle 3, run 7, and pause 2, plus
an unlisted pause-to-run transition at time 9. It never dispatches work.

The [local audit board](../examples/state-audit-board/README.md) reuses that
formula for exact JSON and escaped HTML views under a pinned app lock.

## Earliest free slot

`time.earliest_free_slot@1.0.0` finds the earliest fixed-length window that does
not overlap any busy interval. Inputs are `period` (a record with exactly
`start` and `end` signed 64-bit integers), `intervals` (up to 4,096 busy
records of the same shape), and a positive signed integer `duration`. All
values must use the same time unit and range endpoints are half-open.
Input order, repeated intervals and overlap do not change the answer.

Example: period [0,20), busy [0,4), [6,10) and [10,12), duration 4: the
earliest fit is `{"found":true,"slot":{"start":12,"end":16}}`. A valid input
with no fit returns `{"found":false,"slot":null}`. A bad range or duration
fails instead. The atom returns data only; it does not access calendars,
reserve a time, contact anyone, or write state.

## Capacity that changes during the window

[Scheduled capacity](../examples/scheduled-capacity/) models reduced staffing
during maintenance and extra capacity afterward. Both operations accept a
half-open `window`, weighted `demands`, a nonnegative `default_capacity`,
and up to 4,096 `overrides` records with `start`, `end`, and `capacity`.
Overlapping overrides are rejected; touching overrides are allowed. Capacity
outside overrides comes from the default. Demand remains subject to the
same validation and simultaneous int64 limits as the weighted profile.

`time.scheduled_capacity_profile` emits sorted intervals with `start`,
`end`, `demand`, `capacity`, and nonnegative `excess`, coalescing adjacent
identical states. `time.scheduled_capacity_totals` integrates served demand,
idle capacity, and unmet demand as unit-ticks, plus the duration with
unmet demand. Totals are exact decimal strings, even when a span or product
exceeds int64. For the example, the result is 28 served, 2 idle, 18 unmet
unit-ticks and 7 overloaded ticks. Neither operation changes a schedule
or dispatches resources.
