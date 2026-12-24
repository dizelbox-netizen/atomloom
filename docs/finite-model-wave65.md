# Finite formal models and control-flow analyses (Wave65)

Ten pure operations over explicit saved finite models. These do not execute
programs, inspect actual source or binaries, prove the supplied model matches
a real system, infer missing transitions, analyze unbounded programs, or
authorize any action. All conclusions apply only to the caller-provided model
and the exact semantics below. Ordinals are zero-based. Names and action
labels are literal decoded UTF-8 strings, nonempty and at most 64 bytes.
Duplicate names inside a set, duplicate graph arcs (or labelled triples),
malformed/oversized records and cancellation cause whole refusal.

A graph has 1–64 vertices, arcs closed records `{from,to}`, up to 2048,
each endpoint within the declared vertex range; self arcs are valid.
Initial/target/state sets are arrays of distinct vertex ordinals (order
does not affect semantics; reports ascending). Labels are arrays of
distinct name arrays, at most 32 per state. All closed structures described
below reject unknown fields. Bounded fixed-point computations terminate
because sets only monotonically grow or shrink on a finite domain.
No general language parser, unrestricted temporal syntax or external model
integration is implied.

## Branching and linear temporal semantics

- **`logic.evaluate_finite_ctl_model(labels,arcs,initial,formula)`**:
  label rows define state count, initial nonempty. The CTL AST is
  `{op:"atom",label}`, `{op:"true"|"false"}`,
  unary `{op:"not"|"EX"|"AX"|"EF"|"AF"|"EG"|"AG",arg:formula}`,
  binary `{op:"and"|"or"|"EU"|"AU",left:formula,right:formula}`.
  Depth ≤16 counting root as 1, ≤256 AST nodes. Atomic label absent is
  false. EX/AX use existential/universal immediate successor. EF/AF and
  EU/AU are least fixed points (strong until), EG/AG greatest fixed
  points. Deadlock states have an implicit stutter self-loop **for CTL
  only** so no vacuous AX at dead ends. Infinite paths, no fairness
  assumptions. Output `{satisfying,initial_satisfying,all_initial_satisfy,
  stutter_deadlocks}`, state arrays ascending.
- **`logic.evaluate_finite_trace_ltl(labels,formula)`**: 1–128 ordered
  label observations, same AST constants/Boolean operators, unary X/F/G,
  binary U (not CTL syntax). Evaluate all suffix positions; X is strong
  next (false at final observation), F includes current, G holds iff all
  remaining positions satisfy, U strong (right must occur within the
  finite suffix, left at preceding positions). Empty trace refused;
  no infinite continuation, fairness or unobserved future. Return
  `{at_start,satisfying_positions}`.

## Acceptance, fairness and strategies

- **`logic.find_generalized_buchi_accepting_lasso(node_count,arcs,initial,
  acceptance_sets)`**: explicit graph, nonempty initial, ≤8 acceptance
  sets each array of states, possibly empty. A successful infinite walk
  visits at least one state in each acceptance set infinitely often.
  Empty list imposes no acceptance obligations but still needs an
  actual reachable cycle; an empty individual set prevents acceptance.
  **No deadlock stutter** in this operation. Find reachable SCCs; must
  contain an explicit cycle and intersect every acceptance set.
  Choose eligible component by smallest vertex ordinal (anchor);
  prefix is shortest lexicographic node sequence from any initial to
  anchor. Within component visit smallest state of each acceptance set
  in supplied order via shortest lex paths, then return anchor; if
  this produces zero-length loop, take smallest internal successor
  and return. Loop includes both equal anchor endpoints and ≥1 edge.
  Return `{accepted,prefix,loop,component}`; false has empty arrays.
  This witness need not be globally shortest lasso, no fairness imposed.
- **`logic.audit_periodic_action_fairness(loop,rules)`**: 1–128 explicit
  period observations `{enabled:array,taken:string}`; enabled distinct
  ≤32 names, taken must be enabled. ≤32 distinct (action,kind) rules
  `{action,kind:"weak"|"strong"}`. In infinitely repeated supplied period,
  weak fairness requires some taken occurrence if enabled at every
  period position; strong fairness requires some taken occurrence if
  enabled at any position. Rule not required is satisfied. Output
  `{fair,rules:[{action,kind,enabled_positions,taken_positions,required,
  satisfied}]}` in rule order. No assertion that supplied period is
  executable or covers all possible fair runs.
- **`logic.synthesize_turn_based_reachability_strategy(owners,arcs,targets)`**:
  owner array defines 1–64 states, 0 protagonist chooses successor,
  1 adversary chooses successor, target set possibly empty. Win by
  reaching any target in finite time; target immediately wins for either
  owner. Deadlock outside target is losing for protagonist even if
  adversary-owned. No random moves or fairness. Simultaneous attractor
  ranks: target rank0; protagonist predecessor needs some earlier
  winning successor; adversary predecessor needs nonempty successor set
  all earlier winning. Return `{winning,losing,states}` with every
  state row `{state,winning,rank,strategy_successor}`. Winning
  protagonist non-target chooses smallest lower-rank successor;
  losing adversary chooses smallest losing successor if exists.
  Others null; losing rank null. Choices certify this model's winning
  or trapping region, not general program synthesis.
- **`logic.refine_labelled_strong_bisimulation(labels,transitions)`**:
  transitions ≤2048 closed `{from,to,action}` with literal action label,
  duplicate triple invalid; distinct nondeterministic destinations
  allowed, no hidden stutter or epsilon. Initialize partition by exact
  observable label sets. Refine each block by action→set of successor
  blocks signatures until stable; multiplicity irrelevant, action
  names must match. Return `{class_of,classes,refinement_rounds}`,
  canonical class ordinals by first (smallest) state, class members
  ascending, rounds count only strict refinements after initial label
  partition. Strong bisimulation, not trace-language equivalence or DFA
  minimization; no property beyond supplied observable actions/labels.

## Bounded Petri markings

**`logic.explore_bounded_petri_markings(initial,capacity,transitions)`**:
initial/capacity arrays 1–8 places of nonnegative integers ≤16, initial
within capacity. ≤16 closed transitions `{consume:array,produce:array}`,
same dimensions, counts 0..16. A transition enabled when all available
tokens ≥ consumption; fire by subtract then add each place. Capacity
is an **exploration bound**, not an inhibitor or enabling condition:
if any enabled transition from a reachable marking would leave the
bound, refuse the whole operation (Limit). Similarly >4096 discovered
markings or encoded report >1 MiB refuses, no partial graph. BFS assigns
first-discovery IDs in transition input order, no duplicate markings
but separate enabled transition edges including self loops. Return
`{states,deadlocks,state_count}`; rows
`{id,marking,parent,via,successors:[{transition,to}]}`, initial parent/via
null, elsewhere first-discovery parent/transition shortest-depth
witness. Deadlock has no enabled transitions (within a completely
explored model). No inhibitor arcs, timed/stochastic nets, fairness,
unbounded reachability decision or actual workflow execution.

## Control-flow block analyses

Shared inputs blocks 1..64 closed `{uses:array,defines:array}`, each
distinct names ≤32, global variable union ≤64, graph arcs, valid entry
ordinal. Treat each block as performing its upward-exposed uses at
entry then its listed definitions at end; one definition per variable
per block, no kills/unassignment other than redefining previous
definition. Every explicit path possible (no path-condition reasoning).
Reachability from entry, all unreachable block rows retained with
reachable=false and empty analysis sets. Variable name order literal
ascending. These are finite block-summary analyses, not interpretation
of actual source language.

- **`logic.analyze_cfg_live_variables(blocks,arcs,entry)`** backward may
  fixed point from empty sets: out = union successor in, in =
  uses ∪ (out − defines). Output `{blocks:[{block,reachable,live_in,live_out}]}`.
  Infinite loops count only finite reach to a use, no implicit exit
  liveness except supplied use facts.
- **`logic.analyze_cfg_reaching_definitions(blocks,arcs,entry)`** forward
  may fixed point from empty; input union reachable predecessor out, output
  generated block definitions plus remaining inputs not killed by same
  variable definition. Entry initial path contributes empty, loop
  predecessors still included. No invented external definitions. ≤256
  distinct reachable definitions, report ≤1 MiB. Output
  `{blocks:[{block,reachable,reaching_in,reaching_out}]}`, definitions
  rows `{block,variable}` ordered block then variable.
- **`logic.audit_cfg_definite_assignment(blocks,arcs,entry,entry_defined)`**:
  entry_defined distinct names ≤64, included in variable universe.
  Forward must greatest fixed point: start reachable in/out at universe;
  intersect all reachable predecessor out; at entry also intersect
  explicit entry_defined (even on backedges). Output adds defines.
  A use absent from definitely-in is possibly unassigned under supplied
  abstraction. Result
  `{all_reachable_uses_definitely_assigned,blocks:[{block,reachable,
  definitely_in,definitely_out,possibly_unassigned_uses}]}`. Unreachable
  uses do not count against the global flag.

See [editable 11-step formal-model lab](../examples/finite-model-wave65/README.md).
Actual satisfying states from a CTL property feed a turn-based reachability
game target set, with independent finite-trace, Büchi, fairness, bisimulation,
Petri and all three CFG analyses. Python references use direct finite suffix
quantification, independent graph closure, relation-based bisimulation,
explicit last-definition and definitely-defined execution-state exploration,
and path-based liveness. Source-only reference checks do not imply native
execution; matching dual DSL and Go tests are separate gates.
