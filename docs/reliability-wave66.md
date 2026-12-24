# Survival, recurrent events and finite reliability laboratory

Eight exact pure operations. They apply a specified descriptive estimator
or finite model to supplied data; they do not infer actual failure
probability, validate maintenance schedules, establish independent
censoring, predict outcomes or compute statistical significance.
All counts, times, durations and costs are signed int64 inputs with
specified domains; exact arithmetic widens as needed. Reduced rational
strings have no slash for integers. Bounded input, cancellation in
parsing/outer loops and before the 1 MiB whole-result cap; no partial
output. Each subject array row represents one distinct subject; ordinal
identity is implicit, no inference of identities from repeated rows.

* `metrics.left_truncated_product_limit_int(observations)`: 1–256 closed
  {entry,exit,event} rows; 0≤entry<exit; event is boolean. At any exit
  tick t, risk set comprises entry<t≤exit (entry tied at t is not yet
  eligible); all event/censor exits tied at t share the pre-tick risk
  set. Multiply by (risk−events)/risk, starting product at 1. Outputs
  each distinct exit tick, risk, events, censored and survival product.
  Left truncation requires appropriate delayed-entry and censoring
  assumptions for population survival interpretation. Gaps with no
  observable support carry the numerical product without information
  on hazard inside the gap; not a claim of identifiable survival there.
* `metrics.recurrent_event_mean_cumulative_int(subjects)`: 1–128 closed
  {end,events} rows, all observed from time 0 through inclusive end≥0;
  each events array contains nondecreasing integer ticks in [0,end],
  repeated tied events allowed; ≤1024 total events. At each distinct
  event or observation end tick use all subjects end≥tick in risk,
  add total event count/risk to mean cumulative function; censor
  after same-tick events. Recurrent events do not remove subjects.
  Outputs tick, risk, events, censored and cumulative mean. Independent
  observation ending appropriate to target estimand is caller assumption.
* `metrics.multistate_aalen_johansen_int(histories,state_count)`: 2–6
  states numbered 0…n−1, 1–64 closed {start_state,end,transitions}
  histories, common start time 0, inclusive end≥0; each transition
  {tick,to} has strictly increasing tick>0 up to end and different
  valid destination (≤256 transitions total). Missing transitions
  cannot be inferred; caller supplies complete observed paths.
  At each distinct transition tick count pre-tick risk by state and
  simultaneous transition counts; subjects ending at tick remain in
  pre-tick risk. Form I+dA where off-diagonal dA_ij=events_ij/risk_i,
  diagonal negative row sum, zero-risk row identity update. Multiply
  chronological product starting identity. Outputs risk vector,
  transition count matrix and exact product matrix. Rows correspond to
  hypothetical initial states, not individual subjects; zero-risk identity
  updates indicate absent information, not known persistence. Censor-only
  times do not emit rows but affect later risk. Interpreting general
  transition probabilities requires appropriate Markov and censoring
  assumptions; atom reports the finite product only.
* `metrics.grouped_actuarial_life_table_int(initial,intervals)`: positive
  initial N; 1–256 closed {end,events,censored} rows, strictly increasing
  end ticks starting after 0; nonnegative counts, events+censored≤remaining
  N, no intervals after exhausted cohort. Effective risk N−C/2, interval
  survival 1−D/(N−C/2), multiply chronological factors; remove D+C
  afterwards. Outputs interval start/end, pre-interval N, effective N,
  interval and cumulative survival. Half-censoring convention approximates
  withdrawals uniformly during each group; not exact individual-time KM.
* `metrics.laplace_repair_event_trend_int(ticks,horizon)`: one fixed
  observation horizon T>0, 1–1024 nondecreasing event ticks in [0,T],
  ties allowed. Signed squared classical standardized mean-time
  statistic L=(mean(t)−T/2)/(T/√(12n)), output sign, L² and exact mean.
  Positive sign means later average event time. Continuous homogeneous
  Poisson fixed-horizon assumptions underlie classical testing; those
  are not tested here, discrete tied times also accepted, no p-value.
* `probability.discrete_renewal_count_pmf_int(lifetimes,horizon)`:
  lifetime support 1–64 closed {duration,weight} rows with distinct
  positive durations and positive weights (relative, normalized by
  sum); horizon 0–128. IID successive lifetimes starting with an
  as-new item at tick 0, instantaneous replacement, renewal at horizon
  counted. Compute F_k=P(sum of first k lifetimes≤horizon) by truncated
  convolution, count PMF F_k−F_{k+1} for all k=0…floor(horizon/min duration)
  including zero-mass counts; also expected count. Horizon zero gives
  point mass zero, zero lifetime refuses; no real lifetime estimate.
* `optimization.minimum_age_replacement_cost_rate_int(lifetimes,ages,preventive_cost,failure_cost)`:
  same supplied IID lifetime law, 1–128 distinct positive candidate ages,
  nonnegative costs. Replace at min(lifetime,age); equality counts as
  failure (failure cost), strictly later lifetime preventive cost.
  Expected cycle cost/expected cycle length under identical independent
  as-new cycles and instantaneous replacement, not expectation of
  individual cost/time ratios. Report sorted candidates with failure
  probability, expected cycle cost/time, exact rate, choose smallest age
  on exact rate tie. Candidate set only, no global optimum over untested
  ages, no real intervention or maintenance recommendation.
* `probability.common_cause_network_reliability_int(node_count,source,target,edges,common_causes,scale)`:
  2–12 nodes, distinct valid source/target. Simple undirected potential
  links {from,to,up_weight} with from<to, unique pairs, weight 0…scale;
  scale positive ≤1,000,000. Common-cause rows {failure_weight,edges}
  where edges is a nonempty unique list of original link ordinals;
  failure_weight also 0…scale. At most 16 Bernoulli variables (link count
  + cause count); each cause independent of other causes and individual
  link states, but active cause switches every listed link down, producing
  correlated effective link states. Overlapping or equal cause edge sets
  allowed as distinct independent switches. Enumerates every binary
  assignment and sums exact masses where source reaches target; returns
  reliability and number of enumerated states (including zero-mass).
  Zero links gives reliability zero. Assumes supplied independent base
  switches and exact probabilities; no real network access or prediction.

[Editable eight-operation reliability lab](../examples/reliability-wave66/).
