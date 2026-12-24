# Finite process mining and workflow conformance (Wave 138)

Eleven pure operations on caller-declared finite synthetic models. They
inspect explicit activity/transition records rather than access actual logs
or infer hidden events, concurrency, causal order, operational reliability
or empirical process quality. Outputs are exact finite witnesses; a
bounded test is not unrestricted workflow or language conformance.
Closed nested shapes, signed int64 ordinals/counts, no floats or booleans
as integers. Rational masses are canonical reduced strings.
Invalid malformed/underflow values, Limit exceeded wire/size upper bounds,
Canceled context. Where stated, a search cap/marking escape returns
`{status:"unknown",reason,witness}` and no partial optimum, probability or
soundness verdict.

## Shared models

Weighted trace records exactly activities array and count (1..1,000,000).
Records 1..128, trace length 0..64. Order matters, duplicate trace
multiplicities additive. Activity or transition IDs are zero based.

Petri model exactly capacity, initial, final vectors with 1..8 places,
integer entries 0..12, initial/final≤capacity; transitions 1..16 records
label (0..1,000,000, or null for silent when supported), consume/produce
vectors length places each 0..12, weight (1..1,000,000). Enabled iff
marking≥consume componentwise; firing subtracts consume then adds
produce. Capacity is the **analysis bound**: an enabled step outside it
is reported unknown, not silently treated as disabled. Self loops,
identical labels, separately declared transitions and zero consume/
produce supported. Label and transition ID distinct. Weight used only
for #11; all model fields validated in every operation. Finite graph
discovery breadth-first with transitions in supplied order; state_limit
is 1..4096 (1..256 for alignment), including initial. Unknown state_limit
or marking_capacity_escape includes predecessor marking, transition
and next_marking. No physical execution.

Complete deterministic finite automaton (DFA) exactly transitions matrix
1..32 states and 1..12 symbols, each entry state ordinal, start state,
accepting array of exactly one Boolean per state. No implicit transition,
silent or hidden symbols.

## 1. process.discover_saved_weighted_directly_follows_profile_int

Inputs alphabet 1..12, weighted traces of activity IDs. Return
total_traces and empty_traces, weighted starts, ends, activity_counts,
directly_follows[from][to]. Every adjacent pair incl. self loops counted,
no wraparound or causal relationship inferred; empty contributes only
to total and empty. Count bounds fit int64.

## 2. process.discover_finite_alpha_candidate_place_pairs_int

alphabet 1..8 and weighted traces as above. Every alphabet label must
occur; immediate repeated activities refuse, not inferred as a supported
loop. Define a→b iff observed directly-follows a,b positive and reverse
zero; internal independence means neither directly-follows direction
seen (distinct labels). Enumerate all disjoint nonempty sets A,B with
all A→B, all internal pairs independent; retain inclusion-maximal pairs
(inclusion in both components). Return starts/ends, candidate_places
input/output ordinal arrays ordered numeric masks A then B, empty_traces.
This is a finite alpha-style structural candidate view, not a guarantee
that resulting model fits the log or is sound. No silent transition
synthesis or actual concurrency inference.

## 3. process.replay_declared_petri_token_deficits_int

Inputs model, transitions explicit ordinal sequence length 0..64.
At each step inject each missing consumed token to enable that specified
transition, record injected per place and resulting marking, then
consume/produce. If injection or result exceeds analysis capacity
unknown with step/marking witness. Return complete steps, total injected,
consumed, produced, ending, final_extra/deficit per place; exact_replay
true only no injection and ending equals final. No implicit inferred
transition, no automatic repair of real records.

## 4. process.minimum_cost_bounded_petri_trace_alignment_int

Inputs model, observed nonnegative labels length 0..16,
log_cost and model_costs (one cost per transition) integers 0..1e6,
state_limit 1..256. Build complete bounded reachable marking graph
first (unknown if any escape or limit); finite product state =
observation position × marking. Log move consumes next label only,
model move fires transition only (incl. silent), synchronous move
fires matching non-silent label and consumes it at cost zero. Minimize
exact nonnegative cost, then number of moves, then move code sequence
(log 0, sync 1+transition ordinal, model 1+transition_count+ordinal).
Final requires complete observation and exact final marking. Output
complete found, cost, moves (kind,label,transition; omitted element
represented by null), or false/null cost/empty moves. Priority-search
whole unknown cap 200,000 attempted edges or 16MiB cumulative queued
path bytes with exact current position/marking. No claim outside
declared complete bounded graph.

## 5. process.audit_bounded_workflow_net_soundness_evidence_int

Inputs model/state_limit. For complete reachable graph return
reachable_markings, final_reachable, final_absorbing (reachable exact
final and no enabled step there), improper_completion_markings (any
reachable marking componentwise contains final marking but differs),
cannot_finish_markings (no path to exact final), dead_transitions
(never enabled across reachable markings). sound_for_declared_model
true iff final reachable and absorbing, all reachable states can
reach final, no improper completion and no dead transition.
This is the specified finite terminal-completion contract, not general
unbounded WF-net theorem or proof of real behavior; capacity/state
escape unknown.

## 6. process.audit_saved_petri_escaping_enabled_transition_evidence_int

Inputs model and weighted traces of **transition ordinals** (not labels).
Each trace must replay with no injection, otherwise Invalid. Every
distinct prefix incl empty/terminal: visits sum multiplicities
of traces starting with that prefix, stops total exactly ending there,
marking, enabled, observed_next (distinct next IDs), escaping_enabled
(enabled minus observed), at_final. Prefixes lexicographic, IDs
ascending; weighted_enabled_count and weighted_escaping_count sum
each prefix count times visits. Unknown if an enabled transition at
a visited prefix moves outside capacity, even if not observed.
At most 8192 distinct prefixes. No statistical precision score or
claim of missing real events.

## 7. process.enumerate_finite_trace_shuffle_factorizations_int

Inputs alphabet 2..8, traces arrays 1..128 each length 0..10; every
label must occur somewhere, duplicate traces collapse support. For
all nontrivial bipartitions with activity 0 in left, increasing left
mask, project support onto left/right independently. Test **complete
shuffle closure** of all pairs of projected words preserving internal
orders; observed support is included by construction. Return partitions
left/right, factorizes, missing_shuffle (first counterexample in
lexicographic projection pair, left-first interleaving traversal;
null when exact), distinct_trace_count. Work cap 200,000 recursive
visits whole unknown with partition/projection witness; no inferred
parallel tasks, probabilistic independence or unbounded language proof.

## 8. process.minimum_cost_global_activity_hide_for_dfa_conformance_int

Inputs complete DFA, traces 1..64 words length 0..64, costs per symbol
0..1e6. Choose one global symbol subset to erase from every word,
then run DFA on retained order. Require all retained words accepted.
Min total one-time hide cost, tie smallest numeric mask; output
complete found, cost, hidden ordinals, traces retained and final_state;
false/null/empty if none. Work cap 1,000,000 symbol visits unknown
candidate_hidden witness. Does not delete source records or claim
semantic equivalence of changed procedures.

## 9. process.count_dfa_accepted_event_partial_order_linearizations_int

Inputs complete DFA, events 0..16 records label and distinct
predecessors event ordinals, no self/cycle (whole Invalid). Count
topological orders of **distinct event IDs** whose symbol word ends
in accepting state, and other orders. Counts canonical integer
strings (each ≤16!), accepted_order/rejected_order lexicographically
first event-order witness or null; empty DAG has one empty order.
Memoize subset/state counts including terminal, state cap 200,000
unknown visited_states; no count collapse of repeated labels.
Declared precedence is not inferred actual causality.

## 10. process.audit_reachable_petri_transition_independence_diamonds_int

Inputs model/state_limit. Complete reachable graph: for each marking
and pair of distinct individually enabled transitions (in increasing
ordinal pair), return marking, transitions, joint_consumption_enabled
(combined consume≤marking), both_orders_enabled (fire individually
in both sequential orders), same_successor (both enabled and equal
final marking), first_then_second and second_then_first resulting
vectors or null. Separate combined-consumption vs sequential
permission; production may enable later consumption even when
simultaneous consumption impossible. Unknown if graph incomplete or
8192 output-pair cap reached, witness marking and transition pair.
No actual concurrency, timing or causality claim.

## 11. process.finite_weighted_petri_observation_completion_mass_int

Inputs model/state_limit and observed labels 0..64. Null transition
labels refuse (no unobserved moves). Complete bounded marking graph.
At each step choose among all enabled transitions proportional to
positive supplied weights, preserve only matching next label. No
enabled transition at a state means zero mass for a further observation;
no invented self step. Return prefix_mass (initial "1" and each prefix),
observation_mass, final_and_observation_mass, conditional_final_given_observation
(null when observation mass zero). Exact rational state-mass updates in
ascending marking-ordinal order; cap 200,000 matching transition
contributions and reduced numerator/denominator bit length 16,384
(including totals/conditional). Whole unknown with step and marking/
transition evidence when available. Weights are declared models, not
fit data or probability guarantees.

## Editable Lab and verification

See examples/process-wave138, eleven explicit steps in JSON and Loom
with separate synthetic input and independent expected output. Python
standard-library oracle uses trace multiset expansion, brute alpha
partitions, complete finite graph traversal, Bellman-Ford alternative
path search, combination-position shuffle enumeration, all hide masks,
all tiny event-ID permutations, and complete tiny weighted event paths.
Actual source-only reference run 114 positives and exact eleven-step
fixture, plus 64 distinct-event DAGs checked against every topological
permutation and 16 exact weighted branch mass conservation pairs.
Native 114 positives/20 refusals dual representations and direct
nonmutation/cancellation tests prepared, not executed; no central
catalog change before reviewed integration.
