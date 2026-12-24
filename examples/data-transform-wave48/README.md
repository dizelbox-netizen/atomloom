# Provider policy robustness
Run python3 -B check.py /path/to/atomloom --expected-cli-sha256 SHA256 using a
verified binary. Independent oracle covers fallback paths, explicit outage
scenarios, jointly observed selected tuples, and policy coverage counts.
The example below is offline and synthetic (not a source credibility assessment).

- [Editable formula](flow.loom), [input](input.json), [expected output](expected.json).
- atomloom run-text flow.loom --input input.json (once merged and verified).
