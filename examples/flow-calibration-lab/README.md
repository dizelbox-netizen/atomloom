# Flow calibration Lab: choose a model or abstain

**Question:** can a simple integer affine model predict the flow rate of a generic water-flow bench from pressure ticks better than an incumbent after calibration, while respecting a declared maximum absolute error?

This is a fully synthetic, offline example; no actual water bench was measured or controlled. Pressure ticks and flow units (ml/min) are illustrative. The result is a recommendation for human review of a model on the supplied data, never permission to install it, change equipment or operate a device. Separate sample IDs are checked, but independent acquisition and real-world generalization must be established outside this formula.

## Open and run in Studio

Search for Gallery cards `flow-calibration-grid`, `flow-calibration-shift`, or `flow-calibration-tradeoff` and explicitly load one, or import one of the three AtomLoom Studio Workspace files. Each contains the same formula and different explicit inputs:

* [Flow-Calibration-Lab-Workspace.json](Flow-Calibration-Lab-Workspace.json): the main scenario; nine candidates, five calibration-feasible, one nondominated; holdout passes.
* [Flow-Calibration-Shift-Workspace.json](Flow-Calibration-Shift-Workspace.json): the identical calibration evidence, changed holdout fixture; result abstain_holdout.
* [Flow-Calibration-Tradeoff-Workspace.json](Flow-Calibration-Tradeoff-Workspace.json): a calibration with multiple nondominated tradeoffs; result abstain_calibration, holdout scoring skipped entirely.

Importing the Workspace only fills the formula editor and structured inputs; use Studio's explicit compile/inspect and pure run controls. All local formula definitions (bench.grid, bench.predict, bench.score, bench.score_offset, bench.score_slope, bench.evaluate_unique, bench.skip_holdout) are in the editable source, composed exclusively from stock versioned native atoms and the existing MAP/IF/ASSERT operators. There is no custom Go scorer, hidden source adapter, live network or action.

## What is enumerated

**predicted_flow_ml_min = slope × pressure_tick + offset**

Supply start, nonzero step and count (1–4) for each parameter. Integer series produce ascending or descending values as declared; two nested bounded MAP controls evaluate the Cartesian product, retaining parameter and observation receipts. Each dataset has at most eight observations, each row requires a unique string id, and the calibration/holdout IDs must be disjoint. Pressure and measured flow are checked int64s by the explicit prediction branch. Checked multiplication, addition and error summaries reject overflow rather than silently truncate.

The example uses slope 2, 3, 4 and offset 0, 1, 2. Inputs are deliberately small; this is a pattern for composing experiments, not a claim that this grid spans all plausible physical models.

## Exact evaluation path

1. Validate dataset identity, grid and sample bounds, positive sample-count floors and nonnegative tolerance/error limits.
2. Generate both axes from input and evaluate every combination against calibration only. Each receipt contains slope, offset, count, within tolerance, signed error sum, sum of absolute errors and maximum absolute error, plus every measured/predicted pair.
3. Filter by calibration sample-count floor and maximum absolute error bound. On the feasible records, compute the Pareto frontier with both absolute-error sum and maximum absolute error minimized. Do not weight them arbitrarily. Equal score vectors and tradeoffs remain on the frontier.
4. If the frontier is not a singleton, return abstain_calibration; no held-out prediction or incumbent score is computed.
5. Freeze the single candidate's parameters. Evaluate it and the predeclared incumbent on the separate holdout, independently of the calibration scores. Return recommend_for_review only if the holdout count floor and held-out maximum-error bound pass and the candidate's absolute-error sum is strictly less than the incumbent's. Otherwise return abstain_holdout. Never choose a new candidate from the holdout.

For the main synthetic input, measured calibration flows are 5, 7, 11 and 14 at pressure ticks 1–4. The unique frontier candidate is slope 3, offset 2, with total absolute error 1 and maximum absolute error 1. At pressure ticks 5 and 6, measured holdout flows are 17 and 20: the selected candidate has error 0, whereas the fixed incumbent (slope 2, offset 2) has total absolute error 11 and maximum absolute error 6. With shifted held-out flows 12 and 14, the incumbent scores 0 and the same frozen candidate scores 11, so the formula abstains. No experiment is fabricated by these fixtures; these are explicit synthetic observations and calculated outputs.

## Reproduce with the stock CLI

    atomloom compile-text flow.loom
    atomloom run-text flow.loom --input input.json
    atomloom run flow.loom.json --input input.json
    atomloom check-workspace Flow-Calibration-Lab-Workspace.json
    atomloom run-workspace Flow-Calibration-Lab-Workspace.json --expect-plan da346f2b6aca7b909404539b50646f396127e6700325177cc950412c029ce8bf --expect-workspace 5cef3394bf31fcf2d003b5d06445a5cc3fcd400eb38333e6e7a39416ec778e9d
    python3 check.py "$(command -v atomloom)"

Use the plan hash only after reviewing the formula; optional exact workspace digest pins the input as well.

flow.loom.json is the equivalent portable bundle compiled from the text source. expected.json is constructed by an independent Python integer oracle, not recorded from native output. verification.json records actual replay on the verified 1418 stock CLI. The checker compares complete calibration candidate, feasibility, frontier and holdout receipt values and byte-identical JSON/text output. It tests ten completed cases including actual caps, reverse grid order, shifted holdout, equal-error holdout, count floor, tradeoff/tie/no-feasible cases, and eight whole refusals (overlap, duplicate, grid/sample limits, zero step, negative bound, malformed selected holdout, checked overflow). It also verifies all three Workspace runs and wrong plan/workspace hash refusals. A malformed withheld measurement deliberately demonstrates that ambiguous calibration never scores the holdout.

The proof only concerns these synthetic fixtures and this reviewed formula. An edited formula/input or different catalog should be checked again; no automatically deployed model or permission is created.
