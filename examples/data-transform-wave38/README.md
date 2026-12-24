# Inspect overlapping keyed two-axis scopes
```loom
loom 1;
formula overlap;
input left: records;
input right: records;
let coverage=records.compare_keyed_rectangle_coverage_int@1.0.0(left=$inputs.left,right=$inputs.right);
let overlaps=records.intersect_keyed_rectangles_int@1.0.0(left=$inputs.left,right=$inputs.right);
output coverage=$steps.coverage;
output overlaps=$steps.overlaps;
```
Example left [{"key":"a","x0":0,"x1":3,"y0":0,"y1":2}], right [{"key":"a","x0":2,"x1":4,"y0":1,"y1":3}] yields left-only 5, right-only 3, both 1. Edit the input and formula, compile-text to JSON and inspect/run either DSL. `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA` checks 150 independent exact cases and six refusals in both forms. No external data.
