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

The [local audit board checker source](../examples/state-audit-board/smoke.py)
describes reuse of that formula for exact JSON and escaped HTML views under
a pinned app lock. Its board manifest and fixtures are not in this source
snapshot. The [portable state transition audit](../examples/state-transition-audit/flow.loom.json)
and [input](../examples/state-transition-audit/input.json) are available
for direct replay.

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


### One-use event tick reconciliation

`time.match_event_ticks_int@1.0.0` accepts nondecreasing arrays of exact
int64 `expected` and `observed` ticks (duplicates retain their zero-based
ordinals), and common nonnegative signed int64 `early` and `late`
tolerances, both inclusive. It never sorts the input or reuses an event.
The closed result has `pairs` records with expected_index, expected_tick,
observed_index, observed_tick, lag (observed minus expected), and
`unmatched_expected` / `unmatched_observed` records with index and tick.
Each ordinal is present exactly once on its own side, and records preserve
their chronological ordinal order. A matched lag fits the signed tolerance;
a difference greater than MaxInt64 is safely treated as unmatched. No
floating-point time calculations or overflow-wrapped lag are used.

Under these common ordered tolerance windows, the earliest feasible
two-pointer matcher maximizes the number of one-to-one pairs without
materializing all possible edges. If the earliest observed tick is too
early for the earliest expected tick, it cannot match a later expected
tick; if too late, the earliest expected tick cannot match any later
observation. Otherwise a maximum matching can include that earliest pair:
if both ordinals are matched elsewhere, exchanging their matches with
later ordinals preserves both inequalities. This is not nearest-neighbor
or minimum-total-lag optimization. Bounds: 8,192 ticks per side, 1 MiB
serialized result; canceled, malformed or oversized input yields no
partial matching.

The [event tick reconciliation](../examples/event-tick-reconciliation)
formula extracts and counts each record array explicitly. Unmatched
observations/expectations describe the supplied captures and chosen
tolerances, not proof of actual task execution, failure or provenance.
The atom has no clock/scheduler, file, database or network effects.

### Walk-forward evaluation windows

`time.walk_forward_windows_int@1.0.0` constructs complete half-open
training and validation intervals inside a caller-supplied signed int64
range [start,end). Require start < end, positive `train_width` and
`validation_width`, `step >= validation_width`, nonnegative `gap`,
and a Boolean `expanding`. All widths use the caller's tick units.

For zero-based fold i, train_end = start + train_width + i·step,
validation_start = train_end + gap, and validation_end =
validation_start + validation_width. Rolling training uses
train_start = start + i·step; expanding training uses the original start.
Only complete folds with validation_end ≤ end are included. Output rows
contain `fold`, `train_start`, `train_end`, `validation_start`,
`validation_end`, in ascending fold order. Widened arithmetic avoids
overflow even when the global signed range exceeds MaxInt64. No complete
fold yields an empty records array. More than 2,048 complete folds,
malformed input or cancellation refuses the entire result.

Validation windows within this sequence cannot overlap; training windows
may overlap each other and earlier validation windows. The gap is caller
supplied, not an automatic embargo or release-date check. This atom
specifies boundaries only; the caller must independently check source
chronology, actual observation availability, label overlap, fit/transform
policy, final holdout independence and evaluation assumptions. It does
not guarantee absence of future leakage, a valid backtest or profit.
See [the synthetic editable example](../examples/walk-forward-windows/README.md).

### Concurrency-depth duration histogram

`time.interval_depth_histogram_int(period,intervals)` accepts a closed
period and up to 4,096 closed interval records, each exact signed int64
start < end, interpreted half-open. Clip every interval to the period;
duplicates retain their multiplicity. Sweep exact endpoints and return
one row per attained depth (including zero if a positive idle duration
exists), sorted ascending: `depth` int64 and `duration` unsigned decimal
string (wide exact tick duration even across signed extremes). No time
enumeration. Malformed/oversized/canceled inputs produce no partial
result; compact output at most 1 MiB. The supplied intervals are not
independently verified events.

### Distinct-source coverage duration histogram

`time.source_coverage_histogram_int(period,intervals)` accepts a closed
signed int64 start/end half-open period and up to 4,096 closed source,
start,end records, start < end. At most 16 distinct literal nonempty
UTF-8 source labels ≤256 bytes (including intervals outside period;
U+FFFD refused conservatively). Clip to period, count each source as
active whenever at least one of its supplied intervals covers the
tick, so overlapping duplicate intervals from one source do not
multiply source coverage. Return sources arrays and exact wide
nonnegative duration decimal strings for each attained source set,
including empty set if idle. Within each array labels are sorted;
sets ordered by ascending bitmask over all sorted labels (first
label low bit). Reject malformed/oversized/canceled input with no
partial result, compact output ≤1 MiB. No source verification or
inference of completeness.

### Quorum availability windows

`time.quorum_availability_int(period,intervals,quorum)` accepts the
closed signed int64 start/end period and closed source/start/end intervals
with start < end, interpreted half-open. Up to 4,096 intervals, at most
16 distinct nonempty literal UTF-8 source labels ≤256 bytes (including
outside-period intervals; U+FFFD refused). Quorum is exact int64 1–16.
Each source is active if at least one supplied interval covers that tick;
overlapping same-source intervals count once. Clip intervals to the
period, return maximal sorted touching-coalesced half-open start/end
ranges where at least quorum distinct sources are active. Empty result
if not satisfied. Output ≤1 MiB; malformed/oversized/canceled inputs
refuse entirely. No availability verification or booking.

### Prorate an integer amount across irregular intervals

`records.prorate_interval_amount_int(start,end,amount,boundaries)`:
exact signed int64 half-open start < end, signed int64 amount, at most
4,095 strictly increasing interior signed cuts. Allocate absolute
amount proportionally to exact wide piece durations, floor quotas then
distribute leftover units by descending exact fractional remainder
(equal ties lower piece ordinal); restore original sign. Output piece
zero-based ordinal/start/end/amount in chronological order, each amount
exact signed int64, total exactly input amount, no overflow even at
signed endpoints. Empty cuts yields original single interval. No
currency or payment action; caller supplies allocation rationale.
Malformed/oversized/canceled input refuses entirely; compact output
≤1 MiB.
