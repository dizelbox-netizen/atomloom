# Finite causal discovery and model diagnostics

Eight pure operations on a supplied model or contingency counts. They do
not infer a causal DAG from observations, prove a graph is correct,
identify an instrument from data, or justify a real intervention. No
significance tests, p-values, prediction or profit claims.

## Graph contract

Graphs have 2–12 nodes, numbered 0…n−1, and 0–66 directed arcs in closed
records {from,to}. Duplicate arcs, cycles, self loops and unknown nodes
refuse. Node sets are explicit arrays of unique int64 ordinals. All
disjointness requirements below apply even if a set could be empty.
Pure graph operations perform only bounded searches; cancellation is
checked at parsing, in outer enumeration loops and before returning.

* `causal.audit_d_separation(node_count,arcs,left,right,conditioned)`
  returns {separated}. Left and right nonempty, all three sets pairwise
  disjoint. Take ancestors of the union of sets, moralize (connect
  co-parents and forget directions), remove conditioned vertices, and
  test reachability. This decision is graphical, not a data test.
* `causal.enumerate_minimal_backdoor_sets(node_count,arcs,exposure,outcome,candidates)`
  returns {sets,excluded_descendants}. Exposure/outcome are distinct
  single nodes, candidates exclude them. Excludes descendants of the
  exposure and lists them; removes arrows leaving exposure, finds
  inclusion-minimal subsets of remaining caller-supplied candidates
  d-separating exposure from outcome. Empty set is a legitimate solution;
  empty list means no solution under supplied candidates. Order:
  increasing cardinality then numeric bitmask. Does not claim complete
  identification beyond this classical sufficient back-door criterion.
  A candidate must be genuinely observed and usable; caller supplies that.
* `causal.audit_frontdoor_criterion(node_count,arcs,exposure,outcome,mediators)`
  audits the classical joint mediator-set conditions. Distinct exposure
  and outcome, nonempty disjoint mediator set. Additional nonvacuity:
  every mediator must lie on a directed exposure→outcome path and such a
  path must exist. Check interception of **all** directed paths by removing
  the mediator vertices; check exposure–mediator d-separation in the
  graph with exposure outgoing arrows removed; check mediator–outcome
  d-separation given exposure in graph with **all** mediator outgoing
  arrows removed. Emits the four boolean checks plus criterion_met (all
  true). No estimation, positivity test or claim that those variables
  are observed. It is only a sufficient graphical screen under the
  supplied DAG and assumed causal semantics.
* `causal.audit_dag_markov_equivalence(node_count,arcs,other_arcs)`
  compares the undirected skeleton and the set of unshielded colliders
  (i→k←j, i and j nonadjacent); returns both checks and their conjunction.
  Under DAG Markov semantics this is equivalence of d-separation
  statements, not equality of causal directions or numeric distributions.
* `causal.audit_graphical_instrument_criterion(node_count,arcs,instrument,exposure,outcome,conditioned)`
  three distinct single nodes, disjoint conditioning set. Conservative
  graphical screen: instrument and conditioning nodes must be
  non-descendants of exposure; instrument and exposure must not be
  d-separated given conditioning; instrument and outcome must be
  d-separated given conditioning after removing exposure outgoing
  arrows. Returns three checks and their conjunction. Relevance is
  possible graphical connection, **not** actual first-stage strength.
  Does not check exclusion/independence in data, homogeneity, monotonicity,
  selection bias, or identify a numeric effect.

## Binary models

All weights are integers with shared scale 1…1,000,000; each is between
0 and scale inclusive. Every node has at most 6 parents. Parent order
is ascending node ordinal; parent at position j is bit j in table index.
Assignments are arrays of closed records {node,value} where value is
int64 0 or 1 (not boolean), no duplicate nodes per assignment.
Evidence and intervention may be empty; query is a nonempty conjunction.
Evidence/query/intervention may overlap: contradictory evidence in the
effective world gives zero mass and refuses, a contradictory query with
positive evidence yields zero probability. Exact rational outputs in
reduced string form; integer has no slash. At most 4096 enumerated worlds.

* `probability.binary_bayesian_dag_query_int(node_count,arcs,tables,scale,evidence,query,intervention)`:
  table per node in ordinal order, exactly 2^parent_count entries for
  P(node=1 | parents) times scale. Intervention fixes named nodes and
  removes their factors (truncated product); evidence and query apply
  in that intervened distribution, not before it. Outputs
  {evidence_probability,conditional_probability} = P(evidence | do)
  and P(query | evidence,do). Empty intervention gives observational
  query. A zero evidence probability refuses, without partial output.
  Graph factorization and causal validity of do are caller assumptions.
* `causal.binary_scm_counterfactual_int(node_count,arcs,mechanisms,noise_weights,scale,evidence,query,intervention)`:
  each node has one independent binary noise variable, P(noise=1) times
  scale in noise_weights. Mechanism is a truth table per node, exactly
  2^(parent_count+1) integer 0/1 entries; own noise is highest bit.
  Enumerates exogenous assignments, evaluates factual world with no
  intervention and retains factual evidence, then computes query in the
  counterfactual world with **the same** exogenous assignment, replacing
  only intervened mechanisms. Outputs P(factual evidence) and
  P(counterfactual query | factual evidence). Unlike Bayesian query,
  conditioning precedes intervention. Zero factual mass refuses.
  Independence of exogenous variables and deterministic mechanisms are
  explicit model assumptions, not inferred; correlated/unobserved common
  noise must be modeled as an explicit upstream node.

## Empirical exact equality

`metrics.audit_empirical_conditional_independence_int(cells)`: 1–1024
closed {stratum,x,y,count} records; all signed int64 labels, positive
counts; duplicate cells summed exactly. Each stratum has observed
marginal supports; absent cross-cells within these are count zero.
Check n_xy N = n_x n_y for every cross cell in every stratum, bounded
total 65,536 cross cells. Output {independent,strata,first_witness}; witness
is first by ascending signed (stratum,x,y) with exact widened integer
products as strings, or null. Equality only for the supplied finite
counts, not a test of population independence, sample adequacy,
faithfulness or statistical significance.

[Editable causal model example](../examples/causal-wave62/).
