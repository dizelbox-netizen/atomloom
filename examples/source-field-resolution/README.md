# Resolve fields from explicit source priorities

Three fictional source records are reconciled by typed, field-specific rules. A missing price or skipped null never turns into zero; the actual zero from a lower-priority permitted source is selected. A preferred explicit null is recorded with its source, and disagreement with a lower-priority non-null value remains visible. False and the empty string are actual values.

The result is a report of the declared policy, not a judgment of source truth or a registry mutation. Run `atomloom run-text flow.loom --input input.json` or `atomloom run flow.loom.json --input input.json`. Compare both native forms with an independent oracle using `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.
