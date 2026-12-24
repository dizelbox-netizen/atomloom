# Saved session return audit (synthetic)

A transparent AtomLoom formula separates **already recorded** outcomes by
explicit supplied session intervals. It never infers regular/weekend status
from weekday, never requests market data, never produces a trading signal or
changes a position. The Friday/Saturday dates below are made-up teaching
intervals, not an exchange schedule or historical test.

## Try it

For manual Studio use, import `flow.loom` as a formula bundle into Workspace,
paste `input.json` into its sample input, inspect the four local formula
definitions, and choose Preview explicitly. The readable text formula exceeds
the 12 KiB lazy-gallery source limit but fits the 256 KiB manual source limit;
this example is not packaged for the lazy gallery.

Start with the small supplied fixture. Studio Preview has a 2,048-step
budget that includes nested row calls. The 64-row per-collection contract
below is a formula input limit, not a promise every such input fits Preview's
runtime budget. Larger valid inputs may refuse at the execution budget.
Use the locally built CLI to test larger samples separately under its own
bounded execution defaults:

```sh
atomloom run-text examples/saved-session-return-audit/flow.loom --input examples/saved-session-return-audit/input.json
atomloom run examples/saved-session-return-audit/flow.loom.json --input examples/saved-session-return-audit/input.json
```

`expected.json` is an independent synthetic calculation. Run
`python3 examples/saved-session-return-audit/check.py --oracle-only` for the
Python reference checks; to compare both native DSLs, pass the absolute native
CLI path and its independently recorded SHA-256 instead of `--oracle-only`.
The source draft does not itself certify native execution.

## Input and output

Each collection has at most 64 rows. Calendar rows are exactly
`{key,start,end,regime}`; regime is either `regular` or `weekend`.
The key identifies a caller-defined instrument/session calendar; keys must
be nonempty UTF-8 strings of at most 256 bytes, excluding U+FFFD. Signed
64-bit times share the same caller-defined time base (fixture: UTC Unix
seconds). Every interval is half-open, start < end. Calendar intervals for one
key must not overlap, including keys without any observations. Touching is OK.

Observations are exactly
`{id,key,start,end,traded,gross_delta,charged_fee,capital}` with unique,
nonempty string IDs of at most 64 Unicode code points. Monetary-like fields are
signed integer ticks, not actual currency; gross lies in ±10^12, fees and
capital in 0..10^12. A traded row requires positive declared capital.
A nontraded observation must have zero gross, fee and capital. The caller
supplies all entry/exit charges folded into `charged_fee`; this formula does
not model fills or costs independently.

Only **full containment in one supplied interval** gives a regime tag. If an
observation spans multiple intervals, crosses an edge, falls in a gap or
has no calendar key, it is not silently assigned. A touching-end boundary is
allowed for full containment, but a row starting at an interval's end is
outside that interval. The annotated result preserves the original input
order and adds `net_delta = gross_delta − charged_fee`, regime and reason
(`contained`, `crossing`, `gap`, `unknown_key`). The label `unknown` is an
output classification, never an allowed calendar regime.

Each of the three fixed summary rows includes exact observation/trade counts,
gross, fee, net, declared capital sums and the exact ratio of summed net to
summed capital. Nontrades contribute zero to amounts. The ratio is reduced
rational strings or null for zero summed capital. Three zero seed rows make
empty regimes visible; seed counts are discarded and true counts are
recomputed from annotated observations. The result has no blended aggregate,
even with complete coverage. Overlapping/repeated outcome exposure is not
checked beyond unique observation IDs; the ratio can count repeated uses of
capital. It is not compounded return, annual return, portfolio return,
expected profit or evidence that a strategy works.

The fixture yields:

| Regime | Observations | Trades | Gross | Fees | Net | Capital | Ratio |
|---|---:|---:|---:|---:|---:|---:|---|
| regular | 2 | 2 | 13 | 5 | 8 | 200 | 1/25 |
| weekend | 2 | 1 | 12 | 2 | 10 | 200 | 1/20 |
| unknown | 3 | 3 | 93 | 8 | 85 | 300 | 17/60 |

Coverage is deliberately incomplete. Extend the second interval by 15 minutes
to see the crossing and gap rows become weekend; the missing key remains
unknown. Change its label to regular to verify tags are determined by the
calendar, not the date. Invalid overlap, unknown label, malformed observation,
and excessive size refuse the entire run, not a partial report.

## Visible algorithm and separate research gates

The bundle contains only stock atoms, ASSERT and TRANSFORM. It checks the
input cap and row contracts, projects interval fields, calls the stock keyed
interval-containment atom against the whole calendar and each regime subset,
aligns results in original row order using array ZIP, annotates, projects
numerator/denominator, computes exact group ratios and summarizes separately.
Inspect each local definition to see every step and its parameters.

For an actual historical research pipeline, independently establish
point-in-time instrument universe and session calendar, bar boundaries
(`quality.audit_session_buckets_int`), complete known-session coverage,
chronological walk-forward windows (`time.walk_forward_windows_int`),
purging overlapping validation/holdout windows
(`records.purge_overlapping_windows_int`), fills/fees/position and capital
models (see the separate synthetic `saved-paper-bar-ledger` example), and a
separately frozen held-out procedure. This formula does none of those steps
automatically, does not validate an exchange calendar, and does not prove
historical or future performance.
