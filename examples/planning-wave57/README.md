# Saved operational planning portfolio

Run eight independent exact synthetic planning problems in a single editable
formula. Each branch has explicit typed inputs and visible witness outputs:
machine eligibility and maximum load, release-dependent weighted completion,
two-stage no-wait production, batch completion, project duration/cost modes,
preemptible calendar feasibility, periodic service and worker continuity.

The periodic branch is actual dataflow: selected ticks and bound are extracted
from its result by existing typed atoms, then passed to `time.event_gaps`.
A separate empty internal-gap violation list confirms the internal portion of
the solver's proposed bound; the cyclic wrap is verified by the solver and
independent oracle. Project deadline, machine durations and workforce demand
are deliberately separate inputs, not secretly derived from real records.

```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py /path/to/atomloom
```

The 11-step formula, sample inputs and expected outputs are all included.
The independent checker exercises both DSL forms against exhaustive small
references and validates calendar witnesses. No real execution, allocations,
funds or service commitments occur. See [contracts](../../docs/planning-wave57.md).
