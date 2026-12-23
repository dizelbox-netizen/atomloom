# Audit fixed-clock buckets before using a historical sequence

This example uses a fictional sequence, not exchange or price data. The input
contains 30 one-minute observations: 5 labelled morning and 25 labelled main.
All timestamps are UTC seconds. The requested clock grid has origin 0 and
three 15-minute buckets. The caller-supplied main session begins at 06:50 UTC.
The first bucket (06:45–07:00) has all 15 slots occupied but only 10 main
observations, and crosses the session boundary. The second (07:00–07:15)
is complete; the third (07:15–07:30) has no observations and is incomplete.

Run either equivalent editable formula from this directory:

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input.json
```

Both outputs should match `expected.json`. Use only rows with
`complete: true` as eligible clock buckets when evaluating observations
from this same stream. The atom does not calculate returns or invent missing
observations. It does not derive session dates, validate venue calendars,
confirm symbol eligibility, verify the observation values, or guarantee
performance. The caller must supply independently verified session bounds,
date labels and timestamps for each stream and date. Do not relabel a
mixed or unknown bucket, and do not treat absence as a zero value.
