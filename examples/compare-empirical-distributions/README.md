# Compare two supplied empirical distributions

Two atom calls consume four nonempty caller-provided arrays. Numeric drift reports the largest absolute empirical CDF gap, its first ascending signed integer tick, and exact Wasserstein-1 distance in the original tick units. Categorical drift reports exact total variation and each literal category's signed right-minus-left relative frequency. The output is descriptive of the supplied observations; it is not a significance test, forecast, balance guarantee, or evidence of future change.

`flow.loom` and `flow.loom.json` describe the same formula, with fictional `input.json` and oracle-generated `expected.json`. Use `atomloom run-text flow.loom --input input.json` or `atomloom run flow.loom.json --input input.json`. To compare the native results against an independent rational arithmetic oracle, run `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.
