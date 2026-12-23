# Advance a supplied sequence frontier

The fictional saved state records observed ticks before next=-2 and two later pending ranges. A later batch hits the frontier, joins pending ranges, and includes repeats. The formula returns next=-1, pending [1,8], two new unique observations and three repeats. Feed the returned state to a later invocation; replaying the same batch leaves the state unchanged and counts all observations as repeats.

This pure step does not persist a checkpoint, acknowledge a producer, or verify that old state came from actual observations. Run `atomloom run-text flow.loom --input input.json` or `atomloom run flow.loom.json --input input.json`. To check both native forms against an independent finite-set oracle, use `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.
