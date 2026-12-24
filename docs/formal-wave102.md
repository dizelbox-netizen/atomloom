# Bounded formal diagnostics for synthetic finite transition models

These eleven pure operations reason over explicit finite abstract models.
They do not observe, control or certify any real system. They provide exact
finite-model results and witnesses, not statistical claims. The catalog already
has graph reachability, shortest paths, CTL/LTL, strong bisimulation, Petri
markings, DFA comparison/synchronization, Mealy distinguishing and Büchi
lassos; the new contracts address different questions.

## Common model contract

A model is exactly `{state_count,alphabet_size,initial,accepting,edges}`.
State count is 1..12, alphabet size 1..6; states and action symbols are
zero-based integer indices. Initial is a nonempty distinct state set;
accepting is a possibly empty distinct set. Edges are at most 512 closed
`{from,symbol,to}` rows, no duplicate triples. Missing actions and
nondeterministic action outcomes are supported unless a specialized contract
requires a deterministic model. Tau symbol −1 is admitted **only** by the
weak-bisimulation operation. Other operations use visible symbols only.
Accepting sets are used only where specified. Strict typed inputs, bounded
product searches, cancellation and output cap apply. A budget refusal is
never reported as absence of a witness.

- **audit_finite_inductive_invariant**: supplied invariant set must contain
  all initial states and be closed under every edge from a member, including
  unreachable states. Returns all initial violations and escaping edges, not
  merely a reachable-state property.
- **shortest_ordered_milestone_trace**: a trace must visit the 1..8 supplied
  ordered states, avoiding the forbidden set. One state occurrence consumes at
  most one milestone, so repeated consecutive milestones require a later
  visit. States may be repeated. Searches state × consumed-count, returning
  a shortest path including initial/final state, or null. At equal length BFS
  begins with ascending initial states, then ascending symbol/destination.
  This order is deterministic but not globally word-lexicographic when there
  are multiple initial states or nondeterministic successors.
- **shortest_nfa_inclusion_counterexample**: two models with equal alphabet;
  finds a shortest word accepted on the left but not on right, returning
  both possible-state sets. Empty word allowed. BFS over subset pairs, at
  equal length lexicographic symbols, cap4096 discovered pairs.
- **shortest_nfa_current_state_disclosure**: supplied secret state set; a
  feasible observed word discloses current-state membership iff *every*
  possible current state lies in secret. Empty belief is not disclosure.
  Searches beliefs including empty word, shortest then lexical, cap4096.
  This is full-visible-symbol current-state opacity only, not hidden-action
  opacity or a real privacy guarantee.
- **greatest_cross_model_forward_simulation**: greatest asymmetric relation
  where accepting left states must be paired with accepting right states,
  and each left transition has some same-symbol right transition to a related
  pair. Every left initial needs some right initial partner. Returns the
  relation sorted by pair and unmatched initials. This is sufficient, not
  necessary, for language inclusion; it is not equivalence.
- **refine_tau_weak_bisimulation**: saturate tau reflexive-transitive closures
  and visible tau* / symbol / tau* paths; refine strong mutual matching on
  the saturated graph including tau*. Acceptance must agree on related states
  (an explicit state observation). Returns equivalence classes by smallest
  member. Divergence-insensitive; no preservation claim for divergence or
  an arbitrary external specification.
- **audit_partial_action_commutation_diamonds**: deterministic partial
  model; up to 15 distinct ordered canonical action pairs first<second.
  At states where both individual actions are enabled, both two-step orders
  must exist and finish in the same state. Reports count and violations,
  including null for a missing second action. Checks all states, not just
  reachable; does not prove a general independence or reduction theorem.
- **classify_dfa_monitor_prefix_verdict**: deterministic *total* model with
  one initial, supplied prefix up to64. A prefix is permanently accepting
  iff no rejecting continuation exists, permanently rejecting iff no accepting
  continuation exists, otherwise inconclusive. Gives shortest suffix of each
  kind (null if impossible, [] if empty); ties lexical. These are finite-word
  acceptance semantics, not infinite-trace runtime monitoring.
- **find_bounded_fault_observation_ambiguity**: supplied fault-state set and
  delay0..8. Two paths share all visible symbols; the first has visited a
  fault state and taken at least delay edges since its first fault, the second
  never visits a fault state. Searches twin states × postfault age; initial
  fault has age0. Shortest common observed word and two paths, ties ordered
  by initial state pair, symbol, fault successor, fault-free successor.
  A false result means no such finite pair in this entire supplied bounded
  model at that delay; no unobservable symbol, noisy observation, timing
  model, probabilistic interpretation or actual diagnosis.
- **shortest_mealy_homing_word_int**: explicit matching transition and output
  integer matrices, 1..8 states ×1..6 input symbols, total deterministic
  zero-based targets, arbitrary signed integer outputs. Finds shortest fixed
  input word such that each possible output history identifies the *final*
  state, starting from any state. Same-output distinct-state ambiguity pair
  sets propagate; merged pairs or distinct outputs disappear, empty set
  proves homing. This differs from synchronizing (all final states equal)
  and distinguishing (initial state identifiable). BFS cap4096 pair sets,
  lexical tie. No adaptive experiment.
- **audit_reachable_nonblocking_model**: mark all states with any finite path
  to accepting/completed states (including zero-length). Compute reachable
  states from initial set and isolate reachable states without any completion
  path. Reports blocking set and shortest witness path to one, same
  deterministic order as milestone search. Nonblocking is existential progress,
  not universal guaranteed termination or fairness; it differs from
  checking merely an immediate dead-end.

Model size bounds apply before searches. Set/word indexes are exact integer
values, booleans are not integer indexes. No real execution, side effects,
system control, safety certification or permission inference.
