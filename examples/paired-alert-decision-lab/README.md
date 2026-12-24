# Paired alert decision lab: one coherent editable formula

An offline example comparing two alert-scoring rules on the same frozen synthetic holdout. The research question is whether a candidate scoring rule offers better discrimination, useful alerts when false alarms matter, or smaller probability errors. This is a laboratory evidence report, not a model trainer, automatic model selector, or deployment.

## Run

From this directory use:
- atomloom run-text flow.loom --input input.json
- atomloom run flow.json --input input.json

Both represent the same 20 visible steps, 14 structured outputs, and only existing registered pure atoms. Inspect flow.loom in Studio, edit the two thresholds or the data, and run explicitly. No network, instruments, purchases, or external side effects. The exact static fixtures are input.json and expected.json. input-shift.json swaps model score columns on the same cases; input-ties.json makes all scores equal. For each, substitute its file as input and compare the corresponding expected JSON.

## Why multiple criteria matter

In the baseline fixture, the baseline full ROC AUC is 19/32 vs candidate 9/16. Yet at FPR ≤1/4, baseline partial ROC area is 0 vs candidate 5/64. At alert threshold 3/10, model net benefits are 2/7 vs 1/7; at 7/10, they are 1/12 vs 1/8. The preference reverses depending on which measurement and cost ratio are chosen. Tied scores are handled jointly and their rank agreement reported. Lower Brier is better for probability quality, but no single metric guarantees utility elsewhere.

The score columns share case IDs and the observed outcome; independent cohort identity, holdout leakage, probability calibration, threshold preregistration, and transferability are not established by those IDs. All data are synthetic. A reviewer must specify operational costs independently and assess the actual production-relevant sample. No automatic winning model is reported.

## Input and output contracts

cases: one record per case, with a unique homogeneous string or integer id, Boolean event, baseline_score and candidate_score int64 in [0,scale], 1–512 rows (both positive and negative events required). Extra fields are ignored by the projections. scale positive int64; threshold_a, threshold_b strictly between zero and scale (they are arbitrary scenario labels, not required to be ordered); fpr_numerator/fpr_denominator ratio strictly >0 and ≤1.

The output contains paired_count and rank_agreement; for baseline and candidate separately: auc (full tie-aware ROC), curve (one confusion-count row per distinct score), partial_auc (raw area and mean TPR over caller range), brier (reliability, resolution, uncertainty), and the two threshold-specific net-benefit reports with treat-all/treat-none baselines. Existing atoms use canonical reduced rational fields; full AUC/order metrics use integer numerator/denominator, while partial ROC, Brier and utility use decimal strings.

Independent checker: python3 check.py /absolute/path/to/atomloom. This compares both DSL byte-for-byte and independently derives each field using exact Fraction, pair enumeration, direct tied score intervals, empirical decomposition and per-row utility; report fixture reversals and whole refusals for malformed/incomplete/duplicate/over-limit input.
