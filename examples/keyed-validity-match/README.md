# Match effective-dated compound keys

Supplied fictional event ticks are matched to unique, half-open validity intervals under an exact typed compound key. Touching ranges do not overlap, duplicate events are retained, and missing keys differ from gaps/out-of-range ticks. Matched interval ordinals refer to the original interval input, not sorted positions.

This is containment in supplied intervals only, not independent evidence of validity, record availability or freshness. Run `atomloom run-text flow.loom --input input.json` or `atomloom run flow.loom.json --input input.json`. Compare native output against an independent brute-force oracle with `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.
