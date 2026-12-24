# Project capacity investment lab

Should a small project hire extra shared-resource capacity to finish faster, and at what cost? This offline research lab compares up to eight explicitly proposed alternatives against one unchanged task network, rather than pretending to optimize unknown real-life data.

## Run or edit

Use the single authored `examples/project-capacity-investment-lab/flow.loom` bundle, which contains a transparent row evaluator and the entry formula. Load the authored formula and the accompanying JSON input as a bundle in Studio, or from the example directory:

```
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input-accelerate.json
atomloom run flow.loom.json --input input-no-option.json
```

The portable JSON is a direct typed representation of the authored formula. There are no external scripts or opaque helpers in execution: the Python oracle is verification only. Every step's input and output can be inspected and edited. TRANSFORM evaluates candidates sequentially, fails closed on a malformed candidate and emits no partial result. Candidate count capped at eight; unique string IDs are sorted and preserve deterministic output ordering. All actual schedule logic is the existing bounded exact project scheduling atom and all cost, filtering and Pareto steps are named standard atoms.

| Candidate | Capacity | Modeled investment | Earliest finish (ticks) |
|---|---:|---:|---:|
| one-infeasible | 1 | 110 | impossible |
| two-lean | 2 | 210 | 9 |
| three-balanced | 3 | 310 | 7 |
| four-fast | 4 | 410 | 6 |
| five-fastest | 5 | 510 | 4 |
| six-extra | 6 | 610 | 4 |

The latter is strictly dominated by capacity five. With a deadline of six ticks and budget 450, the shortlist contains only capacity four. With deadline four and budget 600, only capacity five is eligible. With deadline six and budget 300, the lab abstains. If equally good alternatives exist, all ties remain visible; no arbitrary winner is implied.

## Input contract

- `tasks`: at most five closed records `{duration,demand,predecessors}`. Positive integer duration (<=10), nonnegative integer demand; predecessor indices refer to original task order. Each task takes its demand on every occupied half-open tick. Predecessors finish before or at successor start.
- `scenarios`: one to eight records with unique string `id`, nonnegative integer `capacity`, and nonnegative integer `mobilization`. Extra scenario metadata is not used. Capacity is a fixed concurrent resource pool for the whole scenario.
- `horizon`: 0..10 integer ticks; impossible schedules are retained as explicit infeasible alternatives.
- `capacity_rate`: nonnegative price per unit of capacity for the whole project, not per-tick cost. `investment = capacity * capacity_rate + mobilization`; signed 64-bit arithmetic refuses overflow.
- `deadline`, `budget`: nonnegative inclusive limits. The horizon remains the same across every candidate even if the deadline is shorter.

## Output contract

`options` has each scenario's ID, input capacity and mobilization, calculated investment, feasibility, makespan and a start tick per original task. Infeasible alternatives retain null makespan and no starts. `feasible` and `infeasible` split all candidates without silently discarding impossible alternatives. `frontier` gives non-dominated feasible scenarios minimizing both investment and makespan. `eligible` retains only scenarios satisfying inclusive deadline and budget. `shortlist` is the non-dominated eligible subset. `shortlist_count` and `decision` summarize `review_shortlist` or `abstain_no_eligible_option`; neither performs procurement or approves real work.

Verification: `python3 -B check.py /absolute/path/to/atomloom EXPECTED_CLI_SHA256` compares both DSL native results with independent enumeration of every possible start vector and pairwise dominance. It covers saved parameter variations, tie preservation, permutation, empty tasks, feasible/infeasible extremes, randomized small task networks, and full rejection of duplicate IDs, wrong bounds/types, malformed task and overflow.

These are deliberately synthetic operational planning inputs, not measured project history, financial advice, supplier quotes, or a recommendation to buy capacity. Durations and resource demands are fully supplied assumptions; there is no measurement, market query, hidden execution or asserted real-world savings.
