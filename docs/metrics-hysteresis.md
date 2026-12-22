# Observed hysteresis confirmation events

`metrics.hysteresis_events_int@1.0.0` consumes `samples:records`,
`enter_threshold:int64`, `exit_threshold:int64`, `enter_count:int64`,
`exit_count:int64`, and `max_interval:int64`. Samples must be
exact `{at:int64,value:int64}` rows with strictly increasing ticks.
The caller supplies units and policy; `enter_threshold` must exceed
`exit_threshold`, and both counts and the interval must be positive.

Start inactive. While inactive, each consecutive sample with
`value >= enter_threshold` advances the entry streak. While active,
each consecutive sample with `value <= exit_threshold` advances the exit
streak. Nonqualifying samples discard the pending streak. A gap strictly
larger than `max_interval` discards the previous pending streak before
the current sample; a gap exactly equal to the interval is allowed.
A gap never creates an event or changes the last confirmed state by
itself. An observed sample after a gap can start a new streak.

At the count that confirms a transition, emit one
`{at:int64,since:int64,active:bool}` record. Both ticks are observed:
`since` is the first sample of the confirming streak; `at` is the
sample confirming the new state. Empty and unconfirmed series return
an empty result. No reading values, inferred ticks or diagnoses are
emitted. Nothing is persisted or read from equipment.

The full input is validated before any result, including malformed
tails after potential confirmations. At most 16,384 input rows and
16,384 for each required count are supported; over 4,096 output events
rejects the entire result rather than truncating it. Signed int64 ticks
are compared exactly, including differences larger than the signed
range. There is no calibration or suitability claim.
