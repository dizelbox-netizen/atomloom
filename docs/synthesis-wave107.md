# Finite abstract typed formula research

Eleven pure algorithms for transparent research on caller-declared symbolic
types, operation signatures, expression trees, proposed plans and scenario
scores. They do not consult or mutate the AtomLoom registry, execute an
operation or formula, call a model, use real data or infer permissions.
Operation names are abstract labels, not real callable capability IDs.
These finite tools differ from existing actual Lab expression/chain/pair/
fanout synthesis, draft evaluation, grid tuning, structural crossover
and reference repair. No automatic adoption, deployment or quality claim.

All labels nonempty ASCII [A-Za-z0-9_.-] up to64 bytes. Numerical costs
and limits explicit. Cancellation and global output cap refuse rather than
return partial search results. Optimality/counts only for the supplied
finite model and bounds.

## Structural type terms

A first-order term is exactly {var:name} or {type:constructor,args:[terms]}.
Constructor arguments ordered, at most4; nullary constructors allowed.
Each call has at most128 original term nodes across both trees, depth≤12.
A variable is not a constructor with the same name.

- **unify_first_order_type_terms**: deterministic first-order unification
  with shared variable names, no subtyping, occurs-check (reject cyclic
  equations), constructor/arity mismatch. Traverse equations in argument
  order, prefer binding left variable when possible. Successful result
  includes normalized substitution and common instantiated term, which may
  contain free variables. Failure reason occurs or constructor_mismatch
  and null substitution/unified. At most4096 equation visits; occurs check
  on memoized original DAG, normalized expansion cap512 visits and depth48
  across result. Expansion/refusal does not mean non-unifiable.
- **anti_unify_ground_type_terms**: ground terms only. Preserve equal
  constructors/arity recursively; replace mismatching oriented subtree
  pairs with variables G0,G1,... in first preorder occurrence order.
  Repeated same mismatch pair gets same variable, including its direction.
  Returns least-general first-order generalization and both exact
  substitutions reconstituting original trees, not an inferred real
  generic operation.

## Finite exact-type signature model

Signatures (0..32) exactly {id,inputs,output,cost}; ID distinct,
input types ordered array length0..4 (repeats allowed), one output type,
nonnegative cost≤1,000,000. Source and target type sets distinct as
specified; total type universe ≤12 across signatures and explicit labels.
Simple types are exact strings only, not the structural terms above;
no subtype, overload resolution or resource consumption. A repeated type
input can reuse the same available type in shared construction, while
expression trees count separate occurrences. Sources are supplied type
capabilities, not actual values or authorization.

- **derive_typed_signature_closure**: supplied source types at round0.
  Each next synchronous round admits any output type whose complete AND
  input requirement was known at previous round; multiple producers OR,
  choose lexicographically smallest operation ID for the first round.
  Null producer means source; return round/witness for each reachable type,
  unreachable catalog types. Nullary ops produce at round1. No cost ranking.
- **minimum_typed_expression_tree_cost_int**: exact dynamic programming by
  node size≤16, source leaf {source:type} cost0 and operation
  {operation:id,arguments:[trees]} cost given, ordered children.
  Every repeated occurrence pays cost/size, including identical subtrees.
  Choose min total cost, then smaller node count, then canonical Go JSON
  wire lexical order. Return null fields if no derivation within bound.
  Zero-cost cycles are bounded by size; source and nullary operation are
  distinct expression alternatives.
- **minimum_shared_typed_construction_cost_int**: sources initially
  available and reusable; each operation supplies exactly one previously
  unavailable type once, all input types must already be available.
  Exact subset-state DP ≤4096 states; nonempty targets all available
  simultaneously. Min cost, then fewer operation steps, then lexicographic
  operation ID sequence. Returns sequence and final available types.
  Abstract one-witness-per-type model, not arbitrary DAG synthesis, value
  semantics, multiplicity or capacity accounting.
- **minimum_typed_source_addition_cost_int**: distinct additional candidate
  {type,cost} types (≤12, disjoint existing sources). Enumerate all candidate
  subsets and derive full closure; choose min source cost, then fewer
  additions, then sorted type list lexical. Outputs selected additions and
  complete available closure. Operation costs deliberately ignored; this
  asks what initial capabilities are sufficient, not cheapest execution.
- **count_typed_expression_trees_by_size**: count all distinct ordered
  syntactic trees per exact node size1..max_nodes≤20. Source leaves,
  nullary operations and distinct operation IDs are alternatives; repeated
  child types and ordered arguments counted independently, no DAG sharing
  or algebraic equivalence. Exact big-integer counts as decimal strings,
  cap4096 bits. Counts are not a number of useful or valid real formulas.

## Declared abstract compositional plan

Plan exactly {inputs,steps,outputs}; inputs ordered exact type names
≤12 (repeated allowed and are separate inputs), 1..32 step rows
{operation,args}. Node ordinals: inputs first, then steps in order. Each
argument earlier node ordinal of required exact type, args positional
and may repeat; signature ID must exist. Output positions 1..44 each valid
node ordinal, may alias same node deliberately. Plan contains no literals,
actual registry operations/effects, loops or runtime code. It is a
closed abstract typed graph.

- **enumerate_typed_node_rebinding_mutations**: selected zero-based step,
  enumerate all catalog operations with same output type (including original
  op) and all ordered argument choices from earlier matching-type nodes.
  Exclude exact unchanged op/arguments. Outputs deterministic operation ID
  then lexical integer argument order, signed local declared cost delta.
  Global cap256 candidates refuses the whole call if exceeded; no actual
  child created, graph changed or runtime suitability inferred.
- **inspect_typed_subgraph_cut_interface**: nonempty distinct selected
  step ordinals; report every external input node type and exact selected
  consumer step/port positions, every selected node output used by
  nonselected consumers or final output positions. Rows ordered by global
  node ordinal then consumer order. Report selected declared operation cost,
  and nonconvex_reentry when a directed path goes selected→one or more
  nonselected steps→selected. This is a cut-interface diagnostic, not
  proof it can be packaged/executed as an independent real formula.
- **share_identical_typed_expression_nodes**: under an explicit abstract
  assumption of pure deterministic operations, merge repeated exact
  operation ID + ordered already-normalized child-reference tuple;
  keep separate original inputs even if same type. Return new graph
  inputs/steps/outputs (output aliases preserved), old→new node map and
  declared before/after cost sums. No folding, commutativity, type-only
  merging, evaluation, registry identity check, or semantic equivalence
  assertion beyond identical syntax under caller assumption. Dead nodes
  are not pruned. Returned graph is still abstract, not directly executable.

## Declared candidate portfolio

**maximum_diverse_scenario_candidate_portfolio_int** takes 1..12 distinct
candidate rows {id,operations,scores}. Operation label set distinct
≤32, scores equal-length1..16 signed int64 values within ±1,000,000,
higher preferred. Choose exactly count1..candidate count. Every pair
must have symmetric-difference size of operation sets ≥ minimum_distance
0..64 (vacuous for count1). For each declared scenario take max score
among selected candidates, maximize worst scenario-best score, then sum
of scenario-best scores, then lexicographic sorted candidate IDs. Return
selected, scenario best, worst/sum, minimum selected pair distance (null
with one member); null fields if no feasible subset. This is an oracle
portfolio coverage diagnostic, not an achievable switching policy,
real performance, generalization, recommendation or execution guarantee.
