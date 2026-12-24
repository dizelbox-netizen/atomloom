# Offline report from numerical samples

The standard registry contains these pure atoms at version `1.0.0`. The
inputs are already-collected observations, not a connection to monitoring
infrastructure. Choose one integer unit per report (milliseconds below).
Neither fractional values nor numeric strings are rounded or coerced.

For already-saved metrics text, the
[Prometheus parser](../std/prometheus_text.go)
preserves a finite decimal token as a string and the optional millisecond
timestamp as an exact int64. It is separate from the integer-only arithmetic
below and does not fetch an endpoint. The [standalone checker source](../examples/saved-prometheus-samples/check.py)
illustrates its exact sample expectations, but the companion sample formula
is not in this snapshot.
[Compare two saved snapshots with this formula](../examples/prometheus-snapshot-diff/flow.loom)
uses the importer twice and makes its identity and timestamp policy editable.

| Atom | Inputs | Output and rule |
| --- | --- | --- |
| `metrics.pool_windows` | `windows: records` | An array of all samples in the supplied order, without averaging windows. |
| `metrics.percentile_nearest_rank` | `samples: array, percentile: int64` | The integer at rank `ceil(percentile * n / 100)` in the sorted samples, with ranks starting at 1. Percentile 1–100; an empty series is invalid. |
| `metrics.threshold_count` | `samples: array, threshold: int64` | Object `{good, total}`. Equality is good; empty input returns 0/0 counts, not a successful ratio. |
| `metrics.histogram` | `samples: array, bounds: array` | Object `{bounds, counts}` using strictly increasing integer bounds. Every sample belongs to the first bin whose upper bound it is at or below, or the overflow bin. Counts are disjoint, not cumulative. |
| `metrics.window_percentiles` | `windows: records, percentile: int64` | Records `{window, p}` in input order. Windows without samples are omitted, not treated as passing. |
| `metrics.deltas` | `samples: array` | Consecutive differences `samples[i] - samples[i-1]`, ordered as read. Rejects overflow; fewer than two samples returns an empty array. |
| `metrics.rolling_sum` | `samples: array, size: int64` | Full-window sums in input order. A window exceeding int64 is rejected; intermediate sums don't cause spurious overflow. No partial windows. |
| `metrics.rolling_extrema_int` | `samples: array, size: int64` | A row `{start,end,min,max}` per full half-open window using zero-based indices. Signed integer comparisons are exact even at both limits; inputs are not reordered and no partial windows are returned. See the [telemetry fixture](../examples/rolling-telemetry-envelope/flow.loom.json). |
| `metrics.max_drop_int` | `samples: array` | Largest decline from an earlier value to a later one. Returns `{drop,peak_index,trough_index}` in original units, with zero-based indices; a nondecreasing series returns 0 and null indices. |
| `metrics.violation_runs` | `samples: array, threshold: int64` | Maximal consecutive spans of values strictly above threshold, as `{start, end, count}` with zero-based, half-open sample indices. |

The array operations accept at most 16,384 samples; window operations accept
at most 256 windows and 16,384 samples across all windows. Each window is
a record with a unique nonempty string `window` and a `samples` array.
Other fields on a window are not accepted. Histograms use 1–256 bounds, and
rolling size is 1–16,384. Execution may be subject to lower limits. These are finite in-memory operations, not stream
processors. A run index is not an elapsed-time duration; the caller supplies
chronological samples when order matters.

```sh
go run ./cmd/atomloom run examples/metrics-report/flow.loom.json \
  --input examples/metrics-report/input.json
go run ./examples metrics-report
```

The local synthetic example pools two observed windows of different sizes:
99 observations at 100 ms and one at 250 ms in A, and two at 1,000 ms in B.
At a threshold of 250 ms, 100 of 102 requests and one of two observed
windows pass. A third, empty window contributes to neither denominator.
Pooled nearest-rank p95 is 100 ms; averaging the individual 100 ms and
1,000 ms p95s would give 550 ms and answer a different question.

## Compare slopes on saved measurements

The [calibration formula](../examples/robust-calibration-slope/flow.loom)
runs the ordinary least-squares fit and the median of pairwise slopes on
the same samples. The latter takes 2–128 exact signed integer pairs with
unique x values and returns a reduced rational slope without rounding.
It is a descriptive comparison, not a forecast or a diagnosis.

## Group integer measurements by typed keys

`records.group_stats_int@1.0.0` takes `rows: records`, a top-level
`key: string` field name, and a measurement `field: string`. It returns
`{key,count,sum,min,max}` records in first-seen group order.
`records.group_percentile_int@1.0.0` also takes `percentile: int64`
from 1 to 100 and returns `{key,count,p}`, where `p` is the
nearest-rank observed value. The latter does not compute a sum.

Keys may be strings, int64, booleans or explicit null. Integer 1 and
string "1" are different keys, and a missing key is invalid. Measurement
values must already be int64. Sums have exact intermediate arithmetic
and reject a final value outside int64. Maxima, minima and percentiles
do not convert to floating point. Empty input produces no groups.
Limits: 16,384 rows, 4,096 distinct groups and 1 MiB serialized output.

```sh
go run ./examples grouped-integer-metrics
```

The fixture retains distinct integer, string and null groups. One
group sums MaxInt64, 1 and −1 without intermediate overflow; its
50th-percentile observed value is 1.

## Irregular measurements in closed time buckets

`time.bucket_bounds@1.0.0` maps `time` into an origin-aligned half-open
interval using `origin` and a positive `width`. Use identical units for
all coordinates. Alignment takes the mathematical floor, including
negative offsets.

`metrics.bucket_stats_int@1.0.0` and `metrics.bucket_last_int@1.0.0`
accept `samples: records` of exact `{time,value}` int64 pairs plus
`origin`, `width`, and `through`. They sort results by bucket start
and include only buckets ending at or before `through`. They do not
create empty buckets or use values from an unfinished bucket. Invalid
sample rows still reject the operation. The stats output gives
`{start,end,count,sum,min,max}` and checks the final sum for overflow.
The last output gives `{start,end,time,value}`; ties at the latest
time keep the last row in supplied order. No clock or time zone is used.

```sh
go run ./examples closed-temporal-buckets
```

## Resample and integrate an explicit step model

`metrics.step_resample_int@1.0.0` accepts strictly increasing
`samples: records` of exact `{time,value}` int64 pairs and an array
`times`. It returns the last sample at or before each query, in
query order. A query before the first sample is invalid; a query
after the last uses the last value because the chosen model is
step-hold, not because a further measurement was observed.

`metrics.step_integral_int@1.0.0` integrates that same piecewise
constant series over the half-open interval `[start,end)`.
It rejects missing initial coverage or reversed endpoints, and
returns zero for a zero-width interval. A sample at `end`
does not contribute. The result units are value × time;
intermediate integer products and sums are exact, and a final
out-of-range int64 is invalid. Choose the same time unit across
samples and queries. Inputs and outputs are bounded; there is
no clock, interpolation beyond the declared model or I/O.

```sh
go run ./examples causal-step-series
```

## Match dated records to a past reference

`records.join_asof@1.0.0` takes two record arrays, their named int64
time fields, and an inclusive nonnegative `tolerance`. Each left
row matches the latest right row at or before its time only if the
age is within tolerance. The right times must be strictly increasing;
results preserve the supplied left order. A missing match has null
right and age, even if a closer future row exists. Matched rows retain
their original typed fields.

For already paired rows, `metrics.paired_error_int@1.0.0` accepts
named int64 actual and expected columns and an inclusive absolute
error tolerance. It reports count, within, sum of signed errors,
sum of absolute errors and largest absolute error. The error is
actual minus expected. Intermediate arithmetic is exact; a final
unrepresentable int64 fails. Empty input yields zero counts and sums.
These operations do not read a clock or fit anything to future data.

```sh
go run ./examples synthetic-sensor-reconciliation
```

For time 12 the fixture selects time 10 although time 13 is closer.
The error summary reads a separate explicit pairs input.

## Robust spread and weighted nearest-rank percentiles

`metrics.robust_spread_int@1.0.0` accepts a bounded nonempty int64
array. It returns count, the 25th, 50th and 75th nearest-rank values,
their interquartile range, and median absolute deviation. Rank is
the ceiling of percentile × sample count / 100; for an even sample
the median is the lower middle element. MAD uses the same 50th
percentile of exact deviations from that median. An IQR or MAD too
large for int64 fails instead of rounding.

`metrics.weighted_quantile_int@1.0.0` takes strictly typed
`{value,weight}` records with positive int64 weights, plus an integer
percentile from 1 to 100. It finds the first value whose cumulative
weight meets the exact nearest rank. Weights are accumulated without
expanding samples or narrowing the total to int64. Both atoms are
pure, with at most 16,384 input samples.

```sh
go run ./examples robust-integer-summary
```

### Exact bivariate measurements

`metrics.covariance_int` takes typed records, fields `x` and `y`, and a
`mode` of `population` (divide by n) or `sample` (divide by n−1).
`metrics.linear_fit_int` gives least-squares slope and intercept of y on x,
and the integer observation count. Sample covariance and fitting need at
least two pairs; fitting rejects constant x, and supports constant y.

Each rational uses reduced decimal `numerator` and positive
`denominator` strings. Full signed int64 pairs remain exact in the
intermediate calculations and the output; missing fields or wrong types
fail rather than being skipped or coerced. These atoms support up to 8,192
rows. The `exact-sensor-fit` scenario gives population covariance 1, sample
covariance and slope 3/2, and intercept 2/3 from three synthetic points.

### Normalize signed units without rounding

`units.convert_exact` accepts a signed int64 magnitude and explicit
case-sensitive source and target unit names. Supported durations are
`ns`, `us`, `ms`, `s`, `min`, and `h`; storage units are `B`,
`kB`, `MB`, `GB`, `KiB`, `MiB`, and `GiB`.
Conversion rejects unknown or incompatible units, a fractional result, or
an output outside int64. It does not truncate or rely on a narrow
intermediate multiply. Decimal storage units are not binary units.

The exact measurement fixture converts −90 minutes to −5,400 seconds
and 1,536 KiB to 1,572,864 B, preserves MaxInt64 hours when units match,
and converts MinInt64 MiB to −9,007,199,254,740,992 GiB.


### Largest ordered decline

`metrics.max_drop_int@1.0.0` finds the biggest peak-to-later-trough decrease
in a nonempty series of up to 16,384 int64 values. For example, inventory
observations `[100,115,96,108,90,120]` return
`{"drop":25,"peak_index":1,"trough_index":4}`. This is not the range:
the final 120 cannot be used as a peak for an earlier 90. Ties choose the
earliest trough, then the earliest peak. If the exact decrease exceeds
signed int64, the atom returns `invalid` instead of rounding or wrapping.
Run the [inventory loss example](../examples/inventory-loss-scan/flow.loom.json)
to compare this ordered decrease with a rolling min/max envelope:

```sh
atomloom run examples/inventory-loss-scan/flow.loom.json --input examples/inventory-loss-scan/input.json
```

### Report stale versus unobserved telemetry

`metrics.freshness_profile_int` and `metrics.freshness_summary` accept
strictly increasing `samples` records with exact signed integer `time`
and `value` fields, a nonempty half-open window `[start, end)`, and a
positive `max_age` in the same units. Each sample remains fresh until the
next sample or its expiration, whichever comes first. Later data do not
fill earlier gaps. A span before any sample is *unobserved*; an expired
sample without a replacement is *stale*. Both have null values in the profile.
Fresh spans include the timestamp and value of the supporting sample.
Summary tick counts are exact decimal text, including windows wider than
int64. Inputs are capped at 8,192 observations; detailed output is capped
at 4,096 intervals. The [example](../examples/telemetry-freshness/) reports
7 fresh, 3 stale, and 2 unobserved ticks.

### Integer histograms

`records.histogram_int@1.0.0` counts one signed integer field against
2–129 caller-supplied, strictly increasing integer edges. The output
contains every bin (including empty bins), with inclusive `from` and
exclusive `until`. Values below the first edge and at or above the last
edge have separate counts, so the sum accounts for every observation.
This describes the distribution of the supplied sample, not the shape
inside each bin. See the [portable latency formula](../examples/latency-distribution/flow.loom.json).


The [latency board checker source](../examples/latency-distribution/smoke.py)
describes JSON and static HTML rendering of the same bins, with a common
pinned plan and no listener. Its board formula is not in this source
snapshot. Only the portable histogram formula and its [fixture](../examples/latency-distribution/input.json)
are available here for direct replay.

### Distinct values by group

`records.group_distinct_count@1.0.0` returns one record per group in
first-seen order, preserving the group value's type. `rows` counts every
observation and `distinct` counts different values of the requested field
inside that group. Values must be integers, booleans or UTF-8 strings;
the integer `1` and string `"1"` remain different. Missing and null
values are rejected rather than assumed to represent an identifier.
The [coverage example](../examples/source-coverage/flow.loom) counts
duplicate observations within each synthetic feed.


## Compare saved classification labels

`metrics.classification_confusion@1.0.0` takes an ordered
`classes: array` of 1–16 distinct label strings and `rows: records`
of up to 4096 decisions. Each row has exactly two string fields:
`actual` and `predicted`. Both must match the explicit vocabulary.
Labels are nonblank valid UTF-8, up to 64 bytes, with no control
characters. Matching is exact: no normalization, trimming or case
folding. Repeated rows count as separate decisions.

The output contains `total`, `correct`, `cells`, and `per_class`.
Cells are records `{actual,predicted,count}` in actual-then-predicted
order from the class list, including zeros. The per-class records
contain class, support (actual count), predicted count, true
positives, false positives, false negatives, precision and recall.
Precision divides true positives by predicted count; recall by
support. A defined zero is exactly 0/1, while a zero denominator
returns null. Other ratios are reduced `{numerator,denominator}`
signed integers. Empty rows keep the full zero matrix. This atom
reports supplied comparisons, not holdout validity, predictions
for new data or a model recommendation. See the
[saved jq export example](../examples/saved-classification-audit).

## Paired classification transitions

`metrics.paired_classification_transitions` compares predictions for the same labeled cases, in one closed table. It separates both correct, baseline only, candidate only, and both wrong, with a separate count of different wrong predictions. Per-class counts follow the declared class order, including classes with no cases. Capped witnesses are 0-based input ordinals, not case identifiers. This does not choose a model or test statistical significance. See `examples/paired-classification-transitions`.

### Exact paired sign probability

`metrics.paired_sign_test_int@1.0.0` accepts at most 1,024 matched rows,
each containing exactly `left` and `right` as signed int64 values. It counts
`right_greater` (right > left), `right_less` (right < left), `ties`,
`row_count` and `non_tied`. A comparison never subtracts values, so the
signed endpoints are valid even when their difference would overflow.

For n non-tied rows and m = min(right_greater, right_less), the
`two_sided_probability` is exactly min(1, 2 × sum(C(n,k), k=0..m) / 2^n).
The result is a reduced rational object with decimal-string `numerator` and
`denominator`; it is null when n=0 (empty input or all ties). Computation
is integer-only, with no floating approximation. Malformed rows are rejected
and oversized input is rejected without returning partial counts.

This tail probability is conditional on a null model of independent fair
signs after excluding ties. The operation does not test that assumption,
infer independence from matched IDs, estimate effect size, account for
repeated trials or dependence, interpret statistical significance, or select
a winner. Larger right values need not be better. Use a research design that
justifies the model and matching; do not treat the numeric result alone as a
decision or estimate of future performance. The editable example
`examples/paired-sign-test` illustrates unique case IDs and exact sign counts.

## Compare saved binary probability forecasts

`metrics.binary_probability_calibration_int@1.0.0` accepts **1–8,192**
supplied rows with exactly `score: int64` and `actual: bool`. The explicit
positive int64 `scale` maps scores in the closed interval `[0,scale]` to
probabilities; neither a rank score nor a string is silently converted. The
positive int64 `bins` selects 1–128 equally spaced cells.

The returned object has `count`, `scale`, `brier`, and `bins`. Brier is
the sample mean of squared probability errors,
`sum((score/scale - actual)^2) / count`, with false=0 and true=1.
Every ratio is reduced to exact decimal strings `{numerator,denominator}`
with a strictly positive denominator; decimal strings preserve integers
beyond JavaScript's exact numeric range. No floating point is used.

Every bin appears in index order, including empty bins. Bin i covers
`[i/bins, (i+1)/bins)`, except the final bin includes probability 1. Each
record has `index`, `count`, `positive_count`, `predicted_sum` (raw scaled
score sum as decimal text), `mean_predicted_probability` (sum of scores
divided by scale and count), and `observed_positive_fraction` (positives
divided by count). These last two values are null for empty bins;
a defined zero is exactly `{"numerator":"0","denominator":"1"}`. All supplied
rows count independently, including duplicate rows. The output is bounded
to 64 KiB of JSON; invalid input, limits or cancellation return no result.

The existing binary score AUC and curve describe ordering, not calibrated
probability estimates. The [editable example](../examples/probability-calibration-review/)
uses four explicit atoms to compare two saved fictional score tables; both
have AUC 1/1, but Brier scores 1/25 and 4/25. These describe the supplied
observations only, not a calibration fit, model selection, statistical
significance, sample provenance, independence, holdout validity, future
reliability, or financial return.

## Select a subset under one additive integer budget

`optimization.knapsack_01_int@1.0.0(rows: records, capacity: int64)`
is an exact 0/1 knapsack optimizer for a small, discrete, caller-supplied
budget. Rows have only `id: string`, `cost: int64`, and `value: int64`.
Each UTF-8 ID is nonempty, at most 128 bytes, has no control characters,
and is unique by exact string equality (no normalization). Cost and value
are nonnegative; a cost greater than capacity is valid but unselectable.
The atom accepts 0–128 items and capacities 0–8,192. All units are supplied
by the caller.

The selection maximizes the sum of values subject to total cost no greater
than capacity; each row is selectable once. On equal maximum value, it
minimizes total cost; if still tied, it excludes the largest input ordinal
where the two subsets differ (equivalently, the minimum unsigned ordinal
bit mask). This gives a deterministic choice even with repeated numerical
values. A positive-value zero-cost item can be selected once. A zero-value
item is omitted by the tie rules.

The result is `{capacity,total_cost,remaining_capacity,total_value,selected}`.
Capacity/cost values are exact int64, while `total_value` is nonnegative
decimal text because a sum of up to 128 signed maximum integers can exceed
int64. Each selected record has `ordinal` (zero-based), `id`, `cost`, and
`value`, in input order. Unselected records are not emitted. Empty input
returns an empty selection with value "0".

The bounded dynamic program keeps the best objective for each exact
spent cost, comparing exclusion with inclusion from the **previous**
row at spent minus item cost. An equal objective at the same spent
cost retains exclusion; by induction this minimizes the largest
differing ordinal. A final ascending cost scan finds the least spent
among optimal objectives. Two fixed-width objective rows and a bounded
decision bit matrix allow reconstruction without exponential enumeration.
The 128×8,193 state cap bounds time and memory. No floating point,
overflow, or approximate optimization is used. A 64 KiB serialized
output cap, context cancellation or validation failure returns no
partial result.

The [Lab budget example](../examples/lab-budget-selection/) uses
five fictional independent experiments with additive cost and value.
Taking the individually highest value first (A), plus the remaining
affordable D, yields 17 without the free experiment; including E yields
18. The exact optimum is B+C=18 without E, or B+C+E=19 at cost 10.
The formula only chooses a subset of supplied records and counts it.
It does not execute any experiment, verify estimated costs/values, model
dependencies, account for interactions, select a model, spend money,
or guarantee financial return.

### Compare empirical distributions

`metrics.compare_empirical_int@1.0.0(left, right)` accepts two nonempty
arrays of exact signed int64 ticks (at most 8,192 each). It computes the
largest absolute gap between inclusive, right-continuous empirical CDFs,
the first tick in ascending order attaining that gap (null if the gap is
zero), and exact Wasserstein-1 distance in the original tick units. It
reports `left_count`, `right_count`, `max_cdf_gap`, `first_max_tick`, and
`wasserstein_1`. Each ratio is a reduced decimal-string
`{numerator, denominator}` with a positive denominator. Duplicate samples
retain their multiplicity; permutations do not change the result. Wide
distances are not narrowed to int64.

`metrics.categorical_total_variation@1.0.0(left, right)` accepts two
nonempty arrays of exact literal UTF-8 category strings (at most 8,192
each, nonempty categories of at most 128 bytes, 4,096 distinct categories
across both sides). It conservatively refuses U+FFFD, which the JSON
decoder can also produce from an unpaired surrogate. No normalization,
case folding or inference is performed. It returns `left_count`,
`right_count`, `total_variation` (half the sum of absolute empirical
relative-frequency differences), and `categories`, one row per category
ordered by UTF-8 byte order with exact `left_count`, `right_count`, and
signed `right_minus_left` relative frequency. All ratios use reduced
decimal strings. It refuses output above 1 MiB, including JSON escaping.

Both pure atoms reject malformed, empty, over-limit or canceled inputs
without a partial result. These describe only the supplied observations,
not a significance test, p-value, forecast, leakage check, balance
guarantee, or threshold for intervention. See the
[editable synthetic comparison](../examples/compare-empirical-distributions/README.md).


### Adjust supplied p-values

`metrics.adjust_p_values@1.0.0(rows)` accepts 1–2,048 closed records
with exactly `numerator` and `denominator` canonical unsigned decimal
strings (each at most 320 digits, no signs or leading zeros except zero).
Denominators must be positive and values must lie in [0,1]. Unreduced
fractions are accepted; the result is reduced exactly. This includes
the full denominator of the bounded paired sign-test atom.

The output preserves the original zero-based `ordinal` and returns
`p`, `holm`, and `benjamini_hochberg` as reduced exact rational
decimal-string objects. For ascending p-values, Holm takes the running
maximum of capped (m − i + 1) p_i at one-based rank i; Benjamini–Hochberg
takes the suffix minimum of capped m p_i / i. Equal p-values receive
equal adjustments, irrespective of tie ordering. Zero and one are
supported. A 1 MiB compact JSON result limit is enforced; malformed,
over-limit, and canceled inputs produce no partial result.

These are mathematical adjustments of the supplied family only. The
caller remains responsible for defining the appropriate family, the
validity of the input p-values, and the dependence assumptions of the
chosen method (in particular the BH false-discovery-rate guarantee
requires appropriate independence or positive-dependence assumptions).
No significance threshold, selection rule, prediction or profit
guarantee is implied. See [the editable synthetic example](../examples/p-value-adjustment/README.md).

### Explicit paired resample effects

`metrics.paired_resample_effect_int@1.0.0(rows, draws)` accepts 1–1,024
closed records containing exactly signed int64 `left` and `right`,
plus 1–256 caller-supplied index arrays. Each draw has exactly as many
indices as there are paired rows; each index is an exact zero-based
integer in range. Repeated indices are allowed, and duplicate replicate
lists are retained in caller order. The total number of supplied
indices must not exceed 65,536. All rows and indices are checked before
any summary is produced.

The result has an `original` summary and a `replicates` array with a
zero-based `ordinal` and a `summary` per draw. A summary contains
`count`, `right_greater`, `equal`, `right_less`, `mean_delta` and
`median_delta`. Deltas are right minus left, using widened exact integer
arithmetic even across opposite int64 extremes. Median is the middle
delta for odd count or the exact midpoint of the two middle deltas for
even count. Mean and median are reduced signed decimal-string rational
objects with positive denominators. Direction labels indicate only the
sign of the difference, not the desirability of an outcome. Each draw
selects entire pairs, never independent left/right samples.

Malformed, over-limit, or canceled inputs return no partial result;
compact JSON output is limited to 1 MiB. This deterministic primitive
does not generate random samples, validate bootstrap assumptions,
provide confidence intervals or significance, or establish predictive
performance/profit. The caller is responsible for sampling design,
dependence, observation and label chronology, and interpretation. See
[the synthetic explicit-index example](../examples/paired-resample-effect/README.md).
