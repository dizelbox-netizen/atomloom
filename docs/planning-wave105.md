# Bounded abstract resource and scheduling optimization

Eleven pure algorithms on explicit integer finite task models. They do not
schedule real workers, activate equipment, change systems, purchase overtime
or certify safety. Existing assignment, knapsack, fixed interval matching,
single-resource makespan, fixed-order job shop, no-wait flow shop, ordinary
tardiness and preemptive deadline feasibility have different contracts.
All integer computations are bounded and exact. A common search budget
250,000 recursive nodes, permutation leaves or newly examined DP states
(as appropriate) refuses on exhaustion instead of reporting false
infeasibility or optimality. Cancellation and output caps also apply.
Optimality means exhaustive finite model only.

## Shared resource calendar

A capacity matrix has 1..3 resources ×1..16 discrete slots. Matrix entries
0..1,000,000 units. Tasks 1..7 exactly
{duration,earliest,latest,demands,predecessors}. Duration positive and
within horizon; inclusive earliest/latest allowable start integers
0..horizon-duration, earliest≤latest. Demands vector matches resource
count, entries 0..1,000,000. Predecessors are distinct valid other
zero-based task indices, a DAG globally. A nonpreemptive task occupies
slots [start,start+duration) with constant resource demands; predecessor
completion≤successor start. No machine or worker is selected implicitly.
Search by task ordinal and ascending start is deterministic; tests
precedences when both starts assigned and uses exact slot loads.

- **enumerate_resource_calendar_start_support_int** returns exact feasible
  schedule count, the supported starts of each task (sorted), and first
  lexicographic start vector or null. This is globally supported starts,
  not just local cumulative constraint pruning. Feasible false with empty
  support only after complete search.
- **minimum_resource_calendar_overtime_cost_int** accepts base, extra and
  rates matrices identical shape and entry bounds. Base+extra is the
  available capacity, per-slot required overtime=max(load−base,0).
  Objective sum of overtime×rates, nonnegative, first lexicographic tied
  start vector. Returns cost, starts and exact overtime matrix; all null
  if infeasible. Overtime is abstract paid capacity, not purchase.
- **minimum_replanning_start_deviation_int** uses capacity, a baseline start
  vector within horizon (including each task duration), nonnegative weights
  ≤1,000,000, and exact boolean frozen flags. Baseline need not be feasible
  under new windows/capacities. Frozen tasks must keep their baseline
  starts; others optimize sum(weight×absolute shift). Tied lexicographic
  starts; null if infeasible. No claim about other forms of disruption.
- **find_deletion_minimal_calendar_task_conflict_int** checks full tasks;
  if infeasible, tries deleting tasks in ascending ordinal, removing incident
  precedence requirements (induced subset). Returns a deletion-minimal
  infeasible subset under that same calendar, not a minimum-cardinality
  conflict. Every remaining single removal is feasible because removing
  more tasks cannot tighten the induced model. Combined search budget
  across checks, no unverified partial conflict.

## Distinct deterministic scheduling models

- **minimum_weighted_earliness_tardiness_calendar_int**: one nonpreemptive
  machine, horizon1..24, jobs1..7 each
  {duration,release,due,early_cost,late_cost}. Release/due integers within
  horizon, duration positive, cost coefficients0..1,000,000. Objective
  early_cost×max(due−completion,0)+late_cost×max(completion−due,0).
  Enumerates orders and intentional idle starts, no overlap. Lexicographic
  original job start vector tie, null if impossible. Not ordinary
  weighted tardiness, which never penalizes early completion.
- **minimum_open_shop_makespan_int**: duration matrix 1..3 jobs ×1..3
  machines, each operation duration1..100. Every job uses every machine
  exactly once in freely chosen order; no two operations of one job
  overlap, no sharing a machine, no preemption. Enumerates order on each
  machine and each job; rejects cyclic orientations, earliest starts
  from DAG longest paths. Minimum makespan then lexicographic matrix of
  starts in job-major order. No fixed job route, unlike job shop.
- **minimum_blocking_flow_shop_permutation_makespan_int**: matrix1..8 jobs
  ×2..4 machines, duration1..1000. Common job order on all machines, each
  job moves from machine0 to last in sequence. Zero intermediate buffer:
  operation holds current machine through any wait until next machine
  can start. Earliest operation/transfer recurrence for every permutation,
  minimum makespan, lexicographic job order. Returns per-original-job
  start/departure matrices (departure may exceed process completion).
  This differs from no-wait flows where any inter-operation wait disallowed,
  and fixed-order replay where order is not optimized.
- **minimum_job_sequence_scenario_regret_int**: 1..6 scenarios ×1..8 jobs,
  duration1..1000 and shared weights0..1,000,000. All jobs released at0,
  one machine, no idle necessary. Each scenario's own minimum weighted
  completion cost is computed from all orders. Then choose a single
  common order minimizing maximum additive regret relative to those optima.
  Ties lexicographic order. Outputs per-scenario optima/regrets and maximum
  regret. No empirical likelihood or prediction.
- **minimum_family_batch_changeover_completion_int**: jobs1..10 exactly
  {family,duration}, family zero-based from initial_setup vector length1..5,
  duration1..1000, capacity1..job count. Setup matrix square family count;
  initial and transition setup durations0..1000. One batch processor,
  each simultaneous batch has only one family and at most capacity jobs,
  duration=max member duration; setup even same-family uses explicit
  diagonal cost. DP over completed job subset and previous family, minimises
  total elapsed makespan; ties lexicographic sequence of numeric membership
  bit masks (bit0 job0), not lexicographic job-list ordering. Outputs each
  setup start, batch start/end, sorted original jobs and family.
- **find_periodic_phase_collision_free_int**: one shared resource, tasks1..7
  each {period,duration,phases}, period1..24, duration1..period, nonempty
  distinct allowed phases0..period−1. Each task repeats indefinitely at
  that phase; represent occupied integer slots modulo LCM hyperperiod
  ≤240 (including wrap). No two tasks may occupy same slot. Exact count of
  phase assignments and first lexicographic phase vector, null if no
  assignment. Half-open occupancy, touching allowed; no periodic clock drift.
- **minimum_preemptive_slot_restart_cost_int**: single processor with
  horizon given by slot_costs (1..16, 0..1,000,000). Jobs1..5
  {work,release,deadline,activation_cost}; work1..horizon unit slots,
  release/deadline within horizon with release≤deadline, cost0..1,000,000.
  Work can be interrupted/resumed in integer slots; each occupied slot pays
  its slot cost, plus activation cost for starting a job after idle or
  different job. DP time, remaining work vector and previous action.
  Each job receives exactly required slots in [release,deadline); objective
  minimum total cost; ties lexicographic full timeline with idle −1 before
  job0. Outputs timeline and number of charged segments by job. Infeasible
  gives null cost/timeline/segments. No hidden activation duration or
  non-integer preemption. This adds restart cost absent simple preemptive
  feasibility.

All values are explicit abstract task-model parameters. Resource/time
constraints are not inferred from any real system. Bounds may refuse
perfectly feasible larger instances. No real-world safety, fairness,
business outcome or deployment claim.
