# Workforce queue tradeoff Lab

This transparent formula compares hypothetical ordered-queue staffing
pools, under explicit normal and stress conditions. Each scenario has
its own integer cost/eligibility matrix and worker maximum-task limits.
The roster atom enforces eligibility, the task-count bound per worker,
and no consecutive identical worker in the ordered queue. A second
visible nested formula scores only pools which can cover every task
under *both* modeled conditions.

## Run in Studio or from a compatible CLI

Import a Workspace to populate the actual editable formula and the
sample inputs. Inspect both nested definitions. Import and inspection do
not launch any tasks; an explicit preview computes the pure model.
The text and portable JSON describe the same formula.

| Synthetic preset | Workspace | Expected decision |
|---|---|---|
| Base | [workspace.json](workspace.json) | Flexible + steady both remain for review. |
| Tighter fixed budget | [workspace-tight.json](workspace-tight.json) | Steady only. |
| Worst-total budget too low | [workspace-abstain.json](workspace-abstain.json) | No eligible option; abstain. |
| Stress blocks all options | [workspace-stress-blocked.json](workspace-stress-blocked.json) | All stress queues unassigned, no robust candidates. |
| Signed modeled costs | [workspace-signed.json](workspace-signed.json) | Negative arithmetic costs allowed; no real payments. |

From this directory:

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input-tight.json
atomloom check-workspace workspace.json
```

### Material synthetic comparison

| Pool | Fixed cost | Normal optimized cost | Stress optimized cost | Worst total |
|---|---:|---:|---:|---:|
| lean | 0 | 4 | infeasible | — |
| steady | 2 | 4 | 14 | 16 |
| flexible | 7 | 4 | 8 | 15 |
| premium | 12 | 4 | 8 | 20 |

Fixed budget 7 and worst-total budget 16 preserve steady and flexible
as non-dominated review candidates. Premium is dominated by flexible.
Fixed budget 2 admits steady only. Worst-total budget 14 yields no
eligible alternative. Lean is not silently discarded: its normal plan
and full unassigned stress queue remain visible.

### Input/output contract

- `task_ids`: 1–7 unique nonempty string labels, in the exact intended
  queue order. No real task contents, timestamps, links or names are
  required.
- `scenarios`: 1–8 records with unique string `id`, nonnegative integer
  `fixed_cost`, 1–6 unique nonempty `worker_ids` in column order,
  `normal_costs` and `stress_costs` rectangular arrays with one row per
  task and one column per worker (signed int64 cost or null for ineligible),
  plus `normal_max_shifts` and `stress_max_shifts` arrays of nonnegative
  signed-int64 maximum task counts in worker-column order. The stock
  bounded optimizer requires a complete roster, one index per task,
  no adjacent identical indices, and no capacity violation.
- `fixed_budget` and `worst_total_budget`: nonnegative inclusive int64
  model limits. Costs are generic integer units, not payroll data.

Per candidate the output preserves both capacity mappings
(parent label in `left`, cap in `right`), raw normal/stress rosters,
task-to-worker-column mappings (`left` = task ID, `right` = zero-based
index into `worker_ids`), and explicit unassigned arrays. A scenario
which has no full solution returns no claimed assignment and its entire
original task list as unassigned. This is not an optimal partial-assignment
report. Each scenario can choose a different roster after scenario
observation, so robust feasibility means **complete recourse in both
explicit conditions**, not one assignment valid in both conditions.

Only robust-feasible options are scored. Both native decimal-string
scenario optimum costs must fit signed int64 to compare; otherwise the
whole lab refuses. Fixed plus worst cost uses checked int64 arithmetic;
overflow refuses instead of truncating. Frontiers minimize fixed cost
and worst scenario operating cost separately, preserving ties.
Eligibility enforces both supplied budgets. The result is a shortlist
or abstention, not an automatic winner or action.

### Independent verification

```sh
python3 -B check.py /absolute/path/to/atomloom EXPECTED_CLI_SHA256
```

The independent oracle exhaustively enumerates worker index sequences
under each modeled scenario, filters adjacent repeats, capacity and
eligibility, and compares exact signed costs and Pareto dominance.
The checker compares both DSL forms and five byte-pinned workspaces,
including ties, task/option ordering, infeasibility, randomized tiny
examples, overflow and complete malformed-input refusals.

See [the boundaries](../../docs/workforce-queue-tradeoff-lab.md). Every
input is fabricated; nothing schedules real work or contacts any agent.
