# Inspect explicit causal evidence
```loom
loom 1;
formula causal_plan;
input frontier: object;
input events: records;
let gaps=records.find_version_vector_delivery_gaps_int@1.0.0(frontier=$inputs.frontier,events=$inputs.events);
let planned=records.plan_causal_delivery_batches_int@1.0.0(frontier=$inputs.frontier,events=$inputs.events);
output gaps=$steps.gaps;
output planned=$steps.planned;
```
Input `{"frontier":{},"events":[{"actor":"b","counter":1,"clock":{"a":1,"b":1}},{"actor":"a","counter":1,"clock":{"a":1}}]}` plans ordinal 1 before ordinal 0 without executing either. Inspect/edit and compile-text to JSON, run either DSL. `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA` checks 150 independent synthetic exact cases (including ancestry-set comparison) and six refusals. No external action.
