# Inspect observed trace occupancy and overlap evidence
```loom
loom 1;
formula observed_trace;
input spans: records;
let occupancy=records.group_trace_service_occupancy_int@1.0.0(spans=$inputs.spans);
let overlap=records.compare_trace_service_overlap_int@1.0.0(spans=$inputs.spans);
output occupancy=$steps.occupancy;
output overlap=$steps.overlap;
```
Supply explicit saved spans with trace/span/parent identifiers, service, operation and signed64 start/end. No live trace fetch or CPU/causal interpretation. Edit and compile-text to JSON, inspect/run either DSL. `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA` checks 150 independent synthetic cases and six refusals in both forms.
