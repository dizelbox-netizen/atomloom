# Longitudinal saved-source registry research

One editable stock-atom formula for reviewing irregular reports of the same
caller-identified entities from different sources. Import `workspace.json`
in Studio, inspect/edit the graph and JSON, and run the synthetic fixture.
No live websites, source authentication, transactions, state mutation or
background polling are performed.

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input.json
python3 -B check.py /path/to/atomloom --expected-cli-sha256 SHA256
```

Input consists of up to 256 closed capture rows `{entity,source,tick,value}`
with distinct entity/source/tick triples (signed int64 ticks); at most 64
entities, 16 sources per entity. Literal nonempty strings at most 256 UTF-8
bytes; exact duplicate triples, malformed schema and limits wholly refuse.
Identity and source labels are assigned by the caller.

The formula produces exact per-source-pair capture counts and four independent
evidence views: joint recorded disagreements; sampled conflict runs; observed
reversals A–B–A; and compatible same-direction change brackets with nonempty
intersection. The filter steps split pair results with agreement, disagreement,
and unilateral observations; a join-anti identifies entities without a source
pair, preserving first-observed identity order; counts and explicit OR rules
derive a review status. Pair flags may overlap, so their counts must not be
summed as disjoint entities. The final flag is raised for disagreement,
unilateral capture, reversals, an unpaired entity, or no data. Compatible
transition brackets are evidence of possibility only and do not resolve
conflicts.

All source labels and listing states are synthetic. Even an explicit removal
label is only a reported observation. Agreement does not authenticate source
truth; unilateral capture is not an absence or sale; a run does not establish
continuous disagreement; interval overlap does not prove propagation or same
event. This lab does not infer price, status, source trust or cause.
