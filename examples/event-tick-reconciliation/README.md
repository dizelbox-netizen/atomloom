# Reconcile expected and observed event ticks one-to-one

A synthetic local task pulse capture contains expected ticks
[100,110,120,130,130,140] and observed ticks [95,102,111,130,130,145,160].
The caller allows up to 2 ticks early and 5 ticks late, inclusively.
These are caller-defined integer time units, not inherently seconds or
any particular clock.

The formula returns five matched pairs, one unmatched expected tick
(120, ordinal 2), and two unmatched observed ticks (95 and 160).
Both occurrences at 130 remain distinct by their zero-based input
ordinals. The label "unmatched" is relative to the supplied captures
and tolerance, not proof of a missed or extra real execution.

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input.json
```

The formula first calls the pure time.match_event_ticks_int@1.0.0 atom,
then explicitly extracts its three record arrays and counts them with
existing object and record atoms. All seven steps are visible.
Inputs are nondecreasing arrays of exact signed int64 ticks; equal ticks
are allowed and kept in input order. There is no hidden sorting. The
early and late inputs are nonnegative int64 tolerances common to all
expected ticks. A prospective observed tick can match when it is no more
than early ticks before or late ticks after the expected tick.

Each output pair contains expected_index, expected_tick, observed_index,
observed_tick, lag; lag is observed minus expected. Exact signed
arithmetic is used even near MinInt64 and MaxInt64: a pair outside the
tolerance remains unmatched, including differences larger than MaxInt64.
Unmatched rows contain exact index and tick pairs. Arrays are in original
ordinal order, and each input ordinal appears exactly once as a pair
member or an unmatched row.

For the common ordered tolerance windows, earliest feasible matching
maximizes the number of one-to-one pairs. It skips an observed tick too
early for the first remaining expected tick (and hence all later ones);
it skips an expected tick when the first remaining observed tick is
already too late. If earliest ticks match, any maximum matching can
include that pair: when both are otherwise paired with later ticks,
exchanging the two pairs preserves both eligibility inequalities.
The atom does **not** minimize lag or choose the nearest observation.
For expected [0,10], observed [9], early 2 and late 10, it pairs 0 with 9,
not 10 with 9; both choices allow one pair.

Bounds: 8,192 ticks per side, 1 MiB exact serialized result, cancellation
and malformed inputs produce no partial output. Empty streams return
empty arrays or unmatched rows as appropriate. The atom uses no
scheduler, clock, external data, network or file effects.

```sh
python3 check.py /absolute/path/to/atomloom --expected-cli-sha256 CLI_SHA256
```

The checker uses an independent brute-force small bipartite matching
oracle (without a chronological constraint), exact ordinal/lag checks,
and both native formula forms. This is a capture reconciliation tool,
not an inference about actual task execution, provenance or future events.
