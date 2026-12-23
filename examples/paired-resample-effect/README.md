# Explicit paired resample effects

Four fictional pairs include opposite signed 64-bit extremes. Supplied draw lists resample entire pairs using zero-based indices, including repeated indices and repeated replicate lists. The formula reports exact signed right-minus-left means, medians and direction counts for the original and each explicit replicate.

No random draws, confidence interval, hypothesis test, valid sampling design or prediction is supplied. Run `atomloom run-text flow.loom --input input.json` or `atomloom run flow.loom.json --input input.json`. Compare both formats against independent Fraction arithmetic with `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.
