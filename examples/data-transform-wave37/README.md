# Inspect observed event prefixes and continuations
```loom
loom 1;
formula observed;
input sequences: records;
input queries: array;
let trie=records.build_sequence_prefix_trie@1.0.0(sequences=$inputs.sequences);
let result=records.match_sequence_prefix_trie@1.0.0(trie=$steps.trie,queries=$inputs.queries);
output trie=$steps.trie;
output result=$steps.result;
```
Input `{"sequences":[{"key":"a","values":["open","click"]},{"key":"b","values":["open"]}],"queries":[["open"],["open","click"],["open","buy"]]}` shows the exact observed prefix and terminal counts; no unseen events are inferred. Edit, compile-text to JSON, inspect/run either DSL. `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA` checks 150 independent synthetic exact cases and six refusals with both forms.
