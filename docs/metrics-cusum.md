# First cumulative equipment-drift signal

`metrics.cusum_first_signal_int@1.0.0 {samples:records,target:int64,
allowance:int64,threshold:int64} -> object` is a deterministic two-sided
first-signal detector. It does not estimate a baseline, calibrate a
threshold, infer time units, diagnose equipment, or promise predictive
performance.

Each input sample is exactly `{at:int64,value:int64}`. Ticks must be
strictly increasing, with no gaps filled or resampling. The caller
supplies the target, a nonnegative allowance, and a positive inclusive
threshold. Initially both scores are zero. For each sample with
`delta = value - target`:

```text
up   = max(0, up   + delta - allowance)
down = max(0, down - delta - allowance)
```

The first score at or above threshold yields
`{signal:{direction:"up"|"down",at:<original tick>,index:<zero-based int64>}}`.
A first signal cannot be simultaneous because at most one score can
increase on one reading with nonnegative allowance. Empty and no-crossing
inputs both produce `{signal:null}`. No raw reading or score is returned.

All 0–16,384 rows are validated before reporting a result. Duplicate,
out-of-order or malformed tails cannot be hidden by an early signal.
Arithmetic is exact across signed int64 boundaries, including deltas
and accumulated scores beyond the int64 range; only the event index
and original tick are reported as integers.

See the [first-signal formula](../examples/equipment-drift-signal/flow.loom)
and its [fixture](../examples/equipment-drift-signal/input.json) for a
synthetic detector example. The separate held-out threshold comparison
[checker source](../examples/cumulative-drift-lab/check.py) describes a
calibration winner failing a later requirement, but its candidate formulas
and validation fixtures are not in this source snapshot.
