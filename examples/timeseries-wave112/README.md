# Editable masked time-series research laboratory

Open formula.loom or formula.json with input.json in Workspace and explicitly Preview. Edit null samples, phase, split, fixed model weights, candidate breakpoints, penalty and interval endpoints. Eleven independent visible pure model steps; no forecast or actual trading.

Baseline: quadratic center2 level9/slope6/curvature2; seasonal phase medians3/10 and heldout MAE15; fixed AR holdout trajectory8,16,32 regardless of missing truth; hinge k2 training SSE0; analog successors4 and8 mean6; finite TV path0,0,3,3 cost3; held overlap3 and covariance4/9; bridge index2 [-1,2]. Compare expected.json. Note nested lag scores are observed-lag one-step, no causal inference; quadratic/TV/bridge retrospective.

Run `python3 -B check.py --oracle-only` for independent synthetic references. Native dual DSL checker expects explicit CLI and verified SHA-256. This draft does not claim native execution. See docs/timeseries-wave112.md.
