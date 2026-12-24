# Saved systems replay laboratory

The editable formula runs eight independent memory and storage models using
explicit caller-supplied synthetic traces: dirty cache eviction, ASID TLB
invalidation, buddy split/coalesce, copy-on-write fork, WAL crash/checkpoint,
segment cleaning, arrival-dependent disk seek, and parity-stripe write
accounting.

The parity-stripe result feeds two existing typed int64 extractors and
integer addition to form the actual modeled total read+write operation
count. The other branches remain independent saved scenarios, not combined
hardware timings.

```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py /path/to/atomloom
python3 check.py --oracle-only
```

All 11 editable steps, exact synthetic inputs, and expected output are
included. The independent reference-only checker does not execute native
operations; matching native dual forms are separately exercised by the
CLI checker. No live metrics, process allocation, disk write, crash,
device access or real capacity guarantee. See
[exact model contracts](../../docs/systems-replay-wave61.md).
