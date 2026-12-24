# Synthetic saved incident evidence lab

Inspect formula.loom and input.json; all observations are fabricated.
The formula never reads logs, queries an actual monitoring system or
changes state. Caller-provided bounds remain explicit.

    atomloom run-text examples/observability-wave108/formula.loom --input examples/observability-wave108/input.json
    atomloom run examples/observability-wave108/formula.json --input examples/observability-wave108/input.json
    python3 examples/observability-wave108/check.py --oracle-only

Expected results include clock B offset [−1,1], event a→c lag [2,3],
critical path7 and one branch reduction saving only1 because another path
becomes limiting; missing-parent and child count evidence, exclusive wall
ticks [2,6], modular increment possibilities 3/13/23, reset total [6,14],
paired latency median bounds [0,1], symptom Jaccard [1/4,1], uncertain
mean onset lag [−2/3,4/3], outage down slots [1,4] with distinct witnesses.

The independent Python oracle enumerates small integer assignments,
root-started paths, uncertain interval completions, possible modular
increments, paired changes and missing binary status assignments.
115 generated positive references, 11 native refusal cases. Pass a
locally built CLI path and independently recorded SHA-256 instead of
--oracle-only to compare both native DSLs. Source-only preparation does
not prove native execution. See docs/observability-wave108.md.
