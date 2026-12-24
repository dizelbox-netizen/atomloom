# Discrete battery dispatch tradeoff Lab

A single transparent editable formula compares multiple explicit
storage configurations, all under the same artificial tariff and
demand sequence. It shows why minimizing upfront cost and modeled
operating cost together can leave multiple review-worthy choices.

## Open or run

Import a Workspace in Studio (opening it does not run the formula).
Inspect the entry steps and both visible nested definitions, then
launch the pure preview explicitly. You can edit the candidate
configurations, tariffs, demands, endpoint states, and budgets.

| Synthetic scenario | Workspace | Observed formula output |
|---|---|---|
| Base | [workspace.json](workspace.json) | Options one and two are both eligible and non-dominated. |
| Tighter fixed budget | [workspace-tight.json](workspace-tight.json) | Only option one is in the shortlist. |
| Total budget too low | [workspace-abstain.json](workspace-abstain.json) | No eligible option; abstain. |
| Required terminal state | [workspace-endpoint.json](workspace-endpoint.json) | Rate-zero alternative is explicitly infeasible. |
| Signed modeled prices | [workspace-signed.json](workspace-signed.json) | Some operating costs are negative under the toy model; no export. |

From this directory use a compatible stock CLI:

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input-tight.json
atomloom check-workspace workspace.json
```

### Material tradeoff in the base sample

| Candidate | Capacity | Rate | Fixed cost | Modeled operating cost | Total |
|---|---:|---:|---:|---:|---:|
| zero | 0 | 0 | 0 | 31 | 31 |
| one | 1 | 1 | 4 | 23 | 27 |
| two | 2 | 2 | 12 | 15 | 27 |
| three | 3 | 2 | 15 | 15 | 30 |
| slow-two | 2 | 1 | 8 | 23 | 31 |

With fixed budget 12 and total budget 27, one and two both survive the
Pareto shortlist. Three and slow-two are dominated. Under fixed budget 5
only one remains. Under total budget 20 no candidate qualifies. These
are exact outcomes of deliberately constructed values, not observed
energy savings or supplier economics.

### Typed contract

- `demand`: at most 12 nonnegative signed-int64 units per period.
- `prices`: equal-length signed-int64 unit costs. Negative values are
  legal in the model; no export or negative purchase amount is allowed.
- `initial`, `terminal`: common integer endpoint states, each within
  every candidate's capacity. Capacity outside 0..12, rate outside 0..12
  or invalid endpoint states refuse the run rather than silently
  clipping. A valid candidate may still be infeasible.
- `scenarios`: 1–8 records, each with unique string `id`, integer
  `capacity`, integer `max_change`, nonnegative integer `fixed_cost`.
  Extra scenario metadata is unused; candidate order is canonical by ID.
- `fixed_budget`, `total_budget`: nonnegative int64 inclusive review
  limits in the same artificial cost units.

The first transform calls the bounded native exact dispatch atom for
each candidate, preserving its feasibility, exact decimal-string cost,
state vector and purchased decimal-string quantities. The next
transform processes only feasible rows, parsing operating cost and
adding fixed cost with checked signed-int64 arithmetic. If *any*
feasible operating cost does not fit int64 or fixed-plus-operating
overflows, the entire research formula refuses rather than truncating,
dropping or ranking unrepresentable values. Infeasible rows retain null
cost and empty paths. Entry outputs: `options`, `feasible` (annotated
with integer operating and total costs), `infeasible`, `frontier`,
`eligible`, `shortlist`, `shortlist_count`, `decision`. Frontier
and shortlist minimize fixed and operating costs simultaneously; total
cost is a separate inclusive affordability predicate. Review does not
approve procurement or physical execution.

Independent test:

```sh
python3 -B check.py /absolute/path/to/atomloom EXPECTED_CLI_SHA256
```

The checker enumerates complete state histories independently, including
negative prices, empty histories, ties, permutations, infeasibility,
signed extremes, fixed-seed small random examples and whole refusal on
malformed or overflowing data. It compares both DSLs and byte-pinned
workspaces. See the [model boundaries](../../docs/battery-dispatch-tradeoff-lab.md).
