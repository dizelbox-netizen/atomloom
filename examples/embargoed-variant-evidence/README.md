# Compare research variants across an embargoed holdout

A reusable offline research experiment, not a trading system. Three fictional
measurement variants provide integer performance scores on the same cases.
First compare them during an earlier validation period; then evaluate the
frozen choice against the baseline on a separate later period. In this
example, a strong validation result does **not** persist in holdout.

## Open and run

In Studio, explicitly load Gallery card `embargoed-variant-evidence` or import `Validation-Workspace.json`. Only the validation sample is available in the card; the separately supplied holdout remains a manual step. Inspect to see 40 editable top-level calls and their typed
inputs/outputs. Preview executes only these pure local operations. The same
formula is available in the text and portable JSON files.

From this directory, use an independently verified native CLI:

```sh
atomloom run-text flow.loom --input validation.json
atomloom run flow.loom.json --input validation.json
python3 check.py /absolute/path/to/atomloom --expected-cli-sha256 CLI_SHA256
```

The checker runs both formats, verifies results against an independent Python
arithmetic oracle and exercises malformed inputs. It selects a unique strict
head-to-head majority winner on validation, records exact source, validation
and result hashes with the chosen name, then reads the separately supplied
holdout and checks the frozen roster, disjoint case IDs and next embargo. A
tie produces no selection. The native formula does not automatically select,
modify, publish or run a variant. A researcher can instead review its matrix
and explicitly record a choice before viewing a later held-out file.

The holdout is a **public fictional fixture**, so this demonstration is not
evidence that a real researcher was blind to it. For a real project keep the
holdout in a separately controlled source before freezing; confirm that the
feature/decision/label metadata and case matching have a trustworthy provenance.
A source hash fixes bytes, not their origin or the independence of the data.

## Typed input and visible operations

- `previous_end`, `embargo_ticks`, `phase_start`, `phase_end`: signed int64
  ticks on one declared clock. Require positive embargo, nonempty phase
  `[phase_start, phase_end)`, and `phase_start >= previous_end + embargo_ticks`.
  Overflow refuses. Embargo excludes an explicit time span, not inferred leakage.
- `case_windows: records`: exact unique string `case`; `start`, `end`,
  `feature_available`, `decision`, `label_available` are int64 ticks.
  Require `start < end <= feature_available <= decision <= label_available`.
  Retain a case only if its full declared information-to-label span is contained
  in the phase: `start >= phase_start` and `label_available < phase_end`.
  Missing or ill-typed metadata refuses. Excluded case metadata is returned,
  rather than silently treating it as a loss or success.
- `scores: records`: closed `{case,variant,score}`, score is exact int64.
  These are caller-supplied outcomes for an already evaluated experimental
  variant, **not** predictions or simulation of trades. Unknown cases or
  variants and duplicate cells refuse. Missing scores for an excluded case
  are allowed; any missing admitted score refuses.
- `variants: array`: unique ordered string roster. `baseline` and
  `candidate`: distinct named variants for matched comparison. Higher scores
  are explicitly interpreted as better; use comparable units. The paired swap
  diagnostic bounds the admitted set to 1–16 cases.

All 40 steps are existing versioned atoms plus standard ASSERT. The formula
has no special-purpose implementation. The stages are visible: validate
bounds and metadata, enforce unique IDs, construct exact case×variant grid,
filter complete cases by time, expose exclusions, assert no missing retained
cells, compute pairwise wins/losses/ties and per-case regret, match two selected
variants by case, and compute exact sign and swap diagnostics. All outputs are
structured JSON. Pairwise directions follow the roster order; exact score
differences and regret remain decimal strings even beyond signed int64.

## Expected results

| Stage | Time range | Admitted / excluded | Result |
|---|---|---:|---|
| Validation | [2,20), 2-tick embargo from previous end 0 | 4 / 2 | stable beats baseline 4–0 and fragile 3–1 |
| Frozen-pair holdout | [23,40), 3-tick embargo from validation end 20 | 3 / 1 | stable: 1 win, 1 loss, 1 tie; total signed difference −1 |

Validation uses all three variants. The checked holdout uses only baseline and
the explicitly frozen stable variant. The holdout report does not support
the claimed validation superiority: mixed signs, negative aggregate score
difference. Inspect the two structured expected reports.

Sign and swap probabilities are conditional on their respective sign-null
assumptions. This formula does not prove those assumptions, establish
significance, estimate profit, model transaction costs, ensure unseen data,
or certify leakage prevention beyond the supplied metadata. It does not
authorize any live action. Repeat research with independently sourced,
appropriate cases and a preregistered selection rule.
