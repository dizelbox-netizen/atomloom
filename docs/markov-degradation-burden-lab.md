# Markov degradation-burden research lab

[Open the editable lab and workspaces](../examples/markov-degradation-burden-lab/README.md).
This example compares two hypothetical two-state transition models on the same
initial distribution and observation horizon. It separates how often a
degraded state is visited, how persistent degradation can be, and the
first time degradation occurs. Equal average burden need not imply equal
burden distributions.

The model uses normalized caller-supplied integer weights, not real telemetry.
State 0 means normal and state 1 degraded. The occupation count includes
the initial observation and every position after a transition. With seven
transitions, there are eight observed positions. The threshold exposes
each exact high-burden probability bin; it does not add those bins or
silently turn them into a threshold-exceedance probability.

The full PMF is computed by the real `probability.markov_occupation_count_pmf_int`
atom. Independent expected cumulative unit reward from
`probability.markov_finite_horizon_reward_int` is checked against each
PMF's mean, and `probability.markov_first_hit_cdf_int` supplies the distinct
time-to-first-degradation profile. The generic object, record and logic
atoms preserve exact rational values and compare exact equality; the
formula never picks a winner automatically.

All observations are synthetic. A disagreement is model-based sensitivity
evidence, not a real-world reliability estimate. Real use requires an
explicit sampling model, empirically estimated transition probabilities,
external validation, holdout and stationarity review, and domain-dependent
decisions about costs and tolerances. No service is queried or changed.
