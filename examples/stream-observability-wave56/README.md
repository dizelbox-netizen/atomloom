# Saved operational stream lab

A synthetic arrival-order stream includes negative/positive values,
out-of-order events, explicit watermark progress and a late bridging event.
Two replay branches inspect fixed windows and dynamic session merges with
stable arrival-ordinal IDs and actual finalization evidence. Independent
saved request batches feed rolling SLO budget/burn calculations and
multi-window evidence with a minimum observed volume; weighted categories
produce exact rolling top counts.

Two explicit shard inputs feed separate Count-Min sketch builds, then their
actual outputs feed the binary merge and a query. The same inputs feed two
weighted Misra–Gries summaries and an actual binary merge. This is transparent
dataflow, not precomputed shard snapshots masquerading as completed steps.
All 12 editable steps, typed input structure and expected output are visible
in `formula.loom`, `formula.json`, `input.json` and `expected.json`.

Matching installed CLI, from this directory:

```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py /path/to/atomloom
```

All operations are pure calculations, no live logs, requests, persistent
worker or production alerting. Observed evidence cannot prove unseen
events, causal truth or future service reliability. See the
[exact contracts and bounds](../../docs/stream-observability-wave56.md).
