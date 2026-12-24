# Sampled-state monitoring research
This is an editable single formula for irregular saved observations of listings,
services, devices or other entities. Unlike a two-snapshot market registry, it
examines an entire time series without making presence or continuity claims.

Open/import `workspace.json` in AtomLoom Studio to inspect the 24 pure atom
steps, change parameters and manually run the provided fixture. Or run an owned
binary against the saved files:

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input.json
python3 -B check.py /path/to/atomloom --expected-cli-sha256 SHA256
```

The fixture uses **synthetic** listing histories; it has no live website
access, authentication, background polling, mutation, trade or purchase.
State strings are caller-supplied evidence labels. The sample
`removed_explicitly` is simply a synthetic recorded observation, not
inferred sale or proof of anything outside the fixture.

The input JSON contains observations `{entity,tick,state}` (up to 512 rows,
64 distinct entities), maximum allowed adjacent sample gap, cutoff queries
`{id,entity,tick}` (512 max), and half-open windows `{id,start,end}` (32 max).
All ticks are exact integers within ±10^15 and max_gap is 0..2×10^15.
The original atoms enforce their closed contracts and cap output. Duplicate
entity/tick or query/window id, malformed data and invalid bounds refuse
the whole formula, not an incomplete registry.

The output includes observed transition brackets, sample runs, actual gap
profiles, gap-review rows, per-window coverage, exact cutoff observations,
uncertain cutoff reviews, empty-window reviews and explicit counts.
The final review status is the OR of change, excess gap, uncertain cutoff,
empty-window and no-observation indicators, not a health or availability score.

Only an exact sample at a requested cutoff counts as exact observed evidence.
A prior or subsequent sample alone, or two identical labels surrounding the
cutoff, cannot establish the cutoff state; subsequent observations in a
retrospective bracket must never be used as evidence available at the earlier
cutoff. The formula flags the unresolved query for review. No observation is
not evidence of absence or sale. Empty windows apply solely to known entities;
entities that were never sampled can be queried explicitly and remain uncertain.

See the adjacent documentation for the user-facing contract and test coverage.
