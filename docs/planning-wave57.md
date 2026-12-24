# Bounded exact operational planning (Wave57)

Eight pure planning operations over caller-supplied synthetic or saved data. No
external action, clock access, worker dispatch, job submission, allocation or
financial advice. The native operations return an exact optimum **within the
specified finite model and input bounds**, or a precise feasibility result;
invalid/over-limit inputs and cancellation cause whole refusal. The witnesses
are editable proposals, not evidence that real resources are available.

All record fields described below are closed. Ordinals are zero-based positions
in the input, not externally meaningful IDs. Durations, sizes and positive
weights are positive signed int64; costs are nonnegative signed int64. All
arithmetic that can exceed int64 widens to exact integers. String-valued
objectives, loads and start/end times are canonical signed decimal strings.
Integer output fields remain exact signed int64. A valid infeasible result
generally is the closed object `{"feasible":false}` with no fabricated
assignment; the calendar profile returns its own explicit missed-job evidence.
No hidden heuristic fallback or truncated candidate search.

## Scheduling and resource allocation

- **`optimization.minimum_unrelated_machine_makespan_int(durations:array)`**
  takes 1–10 job rows of equal width 1–4 machines. Each cell is the positive
  processing duration of that job on that machine, or null (ineligible).
  Assign every job to exactly one eligible machine. Each machine is available
  at time zero, processes its assigned jobs serially without setup, and has
  no release, precedence or ordering constraint. Minimize maximum exact load.
  Output feasible, makespan, assignment (machine ordinal per job), loads (one
  decimal string per machine). Exhaustive lexicographic assignment traversal
  with safe nondecreasing-load pruning; ties choose lexicographically smallest
  assignment. A job with no eligible machine is valid but infeasible.
- **`optimization.minimum_release_weighted_completion_int(jobs:records,start_tick:int64)`**
  takes 1–8 `{release,duration,weight}` jobs on one serial nonpreemptive
  machine. Start tick and release may be signed; for each candidate order,
  schedule each job at the earliest feasible start (allowing intentional idle
  time if waiting for a later-release job chosen first). Minimize
  sum(weight × (completion − start_tick)), tie by lexicographically smallest
  job permutation. Output objective, order, and schedule
  `[{job,start,end}]`. Exhaustive permutations; all weights positive mean
  extra idle time for a fixed order cannot improve objective.
- **`optimization.minimum_no_wait_flow_shop_makespan_int(jobs:records)`**
  takes 1–8 `{first,second}` positive processing times on serial machine 1 and
  serial machine 2. Every job's second stage begins immediately upon first
  stage completion. Jobs use the same order on both machines (implied by
  nonoverlapping first-stage intervals and immediate second start). No
  preemption, setup, release, buffer or third machine. All available at time
  zero. Minimize final completion; enumerate all permutations, choose smallest
  lexicographic order on tie, computing earliest start satisfying both machines.
  Output makespan, order, schedule `[{job,first_start,second_start,end}]`.
- **`optimization.minimum_parallel_batch_completion_int(jobs:records,capacity:int64)`**
  takes 1–12 `{size,duration,weight}` jobs and positive capacity. All available
  at time zero. One machine executes one batch at a time; sum of sizes in a
  batch ≤ capacity, its duration is max constituent duration, all members
  leave at batch end. No preemption, release, setup or partial completion.
  Minimize weighted sum of completion times. Exact subset recurrence on
  remaining mask M: min over feasible nonempty S⊆M of
  duration(S)×weight(M)+opt(M\S). Reconstruct chronological batches.
  Equal cost chooses lexicographically smallest sequence of integer
  bitmasks (bit i is job i). Output feasible, objective and
  batches `[{jobs,start,end}]` with member ordinals ascending. Oversize job
  gives infeasible, not a partial batch schedule.
- **`optimization.minimum_project_mode_cost_int(tasks:records,arcs:records,deadline:int64)`**
  takes 1–10 tasks `{modes:[{duration,cost}]}`, 1–4 choices per task, ≤65536
  total combinations; arcs ≤45 distinct `{from,to}` task ordinals,
  nonnegative deadline from project time zero. Directed acyclic precedence
  (finish-to-start), no resource interference: unlimited parallel task
  starts when dependencies are complete. Choose one mode per task, minimize
  exact total cost subject to critical-path makespan≤deadline. Exhaustive
  mode-vector search, safe nonnegative-cost prune. Ties choose lexicographically
  smallest mode vector, not shortest makespan. Return feasible, cost,
  makespan, modes, schedule `[{task,mode,start,end}]` in input order.
  Invalid cyclic graph refused; impossible deadline returns infeasible.
- **`optimization.schedule_calendar_preemptive_deadlines_int(jobs:records,availability:records)`**
  takes 0–128 `{release,deadline,duration}` jobs, signed release<deadline,
  positive duration, and 0–128 nonoverlapping signed `{start,end}` half-open
  availability intervals, start<end; unsorted intervals sorted, touching
  accepted. One serial processor, arbitrary preemption/resumption at integer
  ticks with no overhead, each job's work must complete by deadline. EDF
  on the available calendar is feasible iff a feasible preemptive schedule
  exists under these assumptions. Process event boundaries (release,
  completion, deadline, availability end), not individual ticks; equal
  deadlines tie by input ordinal. Output `{feasible,missed_job,segments}`;
  successful missed_job null and chronological nonoverlapping integer
  `[{job,start,end}]` segments, failure has empty segments and one unfinished
  ordinal (earliest deadline among missed at detection or unfinished after
  final interval). Not a minimal infeasibility certificate. Widen tick
  subtraction before comparing; each consumed segment is ≤ remaining duration.
- **`optimization.minimum_periodic_service_gap_int(ticks:array,period:int64,k:int64)`**
  takes 1–18 distinct permitted integer service ticks 0≤tick<positive period,
  1≤k≤count. Select exactly k ticks to minimize largest cyclic gap including
  wrap to next period. Exhaustive combinations over sorted ticks, lexicographic
  sorted tick tuple tie. k=1 gives period; no assumed service jitter or
  calendar discontinuity. Output max_gap (int64) and selected ascending ticks.
- **`optimization.minimum_worker_continuity_switches_int(availability:array,demand:array)`**
  takes 1–16 slot rows, same-width 1–10 booleans (worker available), demand
  one integer 0..worker_count per slot. Choose exactly demand distinct
  available workers in each slot. Each on/off switch between consecutive
  slot assignments costs 1, including all-off before first and after last;
  demand zero is an explicit idle slot, not skipped. Minimize switches over
  all slot choices using subset DP, tie by lexicographically smallest
  sequence of integer worker bitmasks. Cap total evaluated transitions
  at 2,000,000 (whole limit refusal), no arbitrary truncation. Return
  feasible, switches (int64), assignments (nested ascending worker ordinals).
  No shifts/vacation law, labour cost, unequal switching penalty,
  continuity across nonadjacent idle slots or worker preference inference.

## Synthetic operational planning lab

The [editable 11-step example](../examples/planning-wave57/README.md) independently
solves machine assignment, release ordering, no-wait two-stage flow, parallel
batch, mode cost/deadline, preemptible calendar, periodic coverage and continuity
scenarios. The periodic result's actual selected ticks and maximum gap flow to
existing typed extraction atoms and a separate internal-gap audit. The
periodic solver checks the wrap as well; `time.event_gaps` only verifies
internal gaps. No operation launches actual resources.

Independent Python enumerations use complete finite permutations, assignments,
ordered set partitions, mode vectors with path relaxations, calendar
per-tick feasibility-state expansion (small cases), periodic combinations and
worker assignment products. Native dual-form runner also validates arithmetic
extremes, impossible cases and exact witnesses. Source-only fixture generation
and oracle checks are not native execution; consult actual receipts before
claiming the native gate passed.
