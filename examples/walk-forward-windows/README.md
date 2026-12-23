# Construct walk-forward evaluation windows

The synthetic half-open interval [0,11) produces three complete rolling training/validation folds. Each training width is three ticks, the caller's gap is two ticks, and the two-tick validation windows touch but do not overlap. Set `expanding` to true to preserve the first training start. The result contains boundaries only, not samples, labels, strategy results or guarantees about temporal availability.

Run `atomloom run-text flow.loom --input input.json` or `atomloom run flow.loom.json --input input.json`. Compare both native formats against the direct-index oracle with `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.
