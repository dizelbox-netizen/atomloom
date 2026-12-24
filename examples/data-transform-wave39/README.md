# Inspect ranked preferences among proposed alternatives
```loom
loom 1;
formula preference_evidence;
input candidates: array;
input rankings: records;
let counts=records.build_pairwise_preference_counts_int@1.0.0(candidates=$inputs.candidates,rankings=$inputs.rankings);
let paths=records.compute_preference_strong_paths_int@1.0.0(candidates=$inputs.candidates,rankings=$inputs.rankings);
output counts=$steps.counts;
output paths=$steps.paths;
```
Supply explicitly declared alternative identifiers and weighted complete rankings, edit and compile-text to JSON, inspect/run either DSL. `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA` validates 150 synthetic independent exact cases (including brute strongest paths) and six refusals in both forms. No real-world vote or external action.
