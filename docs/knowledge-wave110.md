# Finite declared relation and evidence consistency tools

Eleven pure operations for explicit abstract RDF-like triples, relation
constraints, labeled paths, unary/binary positive rules, support subsets
and conjunctive patterns. No parser replacement (N-Triples codec already
exists), actual ontology, scraped data, LLM, real-world entity discovery,
truth inference, hidden registry or external action. Existing generic
graph reachability, propositional Horn/SAT, functional dependency,
record lineage and source/evidence family audit are different contracts.
All labels are nonempty exact UTF-8 strings≤128 bytes excluding U+FFFD.
No URI interpretation, normalization, type inference beyond supplied
rules, natural-language reasoning, identity matching or implicit
open/closed-world semantics. Cancellation/output caps refuse whole calls.

## Declared triples and schema

Triples exactly {subject,predicate,object}, all labels strings. Lists
≤128 distinct triples, ordered input ordinals. Duplicate rows refuse,
except temporal facts use different contract below. Absent triple is
not a negative assertion. Any result refers only to caller declarations.

- **audit_declared_relation_type_cardinality**: entities1..64
  {id,types}, distinct IDs, each asserted type set≤16 distinct labels.
  Schema1..32 unique predicate rows {predicate,domain,range,min_out,max_out},
  0≤min≤max≤128. Audit each triple for declared predicate and known
  subject/object with exact asserted domain/range membership (no
  subclass inference). Reports undeclared predicate, missing endpoint or
  type mismatch. For every declared entity with asserted domain type,
  count all outgoing triples with that predicate, including ones with
  an invalid range, and check min/max. Undeclared predicate is separate
  violation; unknown/mistyped subject does not get a cardinality row.
  Counts reflect declared evidence, not proof that unavailable real
  facts cannot exist.
- **join_ordered_labeled_relation_paths**: distinct start labels≤64
  (empty allowed), path1..8 {predicate,reverse:boolean}. Match exact
  predicate at each position, reverse traverses object→subject.
  Return every complete node path and supporting input triple ordinals.
  Repeated nodes/edges permitted, exact path length only. Start labels
  sorted, traversal input ordinal order. Bound250,000 recursive calls
  and4096 paths; no partial result or generic shortest path.

## Positive finite relation rules

Rules≤16, distinct IDs, closed {id,kind,left,right,output}. left/output
predicate labels. kind copy: derives (a,output,b) from (a,left,b).
kind inverse: derives (b,output,a) from (a,left,b). For these right
must be empty string. kind compose: right predicate required, derives
(a,output,c) from (a,left,b) and (b,right,c). Transitivity is composition
with same predicate; symmetry is inverse with same predicate. No
negation, quantification beyond these templates, generated constants,
existential witnesses or unbounded term creation.

- **derive_declared_binary_relation_closure**: synchronous rounds,
  initial facts round0, derive least fixed point using only previous
  rounds' facts. Return sorted (subject,predicate,object) facts with
  first derivation round, rule ID and immediate premise triples (initial
  rule null and empty premises). If multiple first-round proofs, smallest
  rule ID then lexical ordered premise tuple wins. Not a full proof
  enumeration. Cap256 closure facts,64 derived rounds and2,000,000
  rule/left/right consideration ticks; cancellation and limit refuse
  instead of claiming closure. Rule semantics not verified real truth.
- **enumerate_minimal_relation_fact_supports**: base≤12 distinct
  triples, target triple. Under same fixed rules, enumerate all
  inclusion-minimal subsets of base positions deriving target.
  Output support ordinal arrays ordered by subset size then increasing
  numeric mask (bit0 first base). Not just cardinality-minimal or a
  single selected proof. Empty support list if no derivation. Same
  closure bounds and shared work cap2,000,000 across all subsets.
- **find_deletion_minimal_relation_inconsistency_core**: base≤12,
  nonempty distinct forbidden triples≤32. A subset is inconsistent
  exactly if its positive closure includes any forbidden triple.
  If full consistent, empty core/violated. Otherwise try deletion in
  ascending ordinal, retain deletion iff still inconsistent; report
  one inclusion/deletion-minimal core and sorted forbidden triples
  it derives. Not minimum-size or every core. Shared closure budget.
- **minimum_relation_fact_deletion_repair**: same model, enumerate
  deletion masks in increasing size then numeric order, select first
  whose retained closure derives no forbidden triple. Returns removed
  and retained original ordinals and minimum deletion count. Empty
  deletion allowed. No actual mutation, cost weighting, or assertion
  removed facts are false. Shared closure budget; if exceeded refuse.

## Explicit identity and type axioms

- **rewrite_declared_entity_equivalence_triples**: equality and
  disequality rows≤128 each, {left,right}; unordered pair canonical
  lexical orientation, duplicates refuse. Self equality permitted,
  self disequality conflict. Union caller-declared equalities only;
  representative smallest label in each resulting class, including
  singleton endpoint labels and labels in the declarations. Rewrite
  subject/object only (predicates untouched), deduplicate rewritten
  triples and preserve original ordinal lists. Report disequality
  pairs in declaration order that collapse. This is an explicit
  equivalence projection, not discovery or verification of real
  identities; inconsistent declaration still yields diagnostic rewrite.
- **audit_declared_subclass_disjoint_type_closure**: asserted
  {entity,type} rows≤128 unique pairs, subclass {child,parent}
  directed rows≤128 distinct, disjoint {left,right} unordered rows≤128
  distinct different types. Total type universe≤64. For each declared
  entity inherit all reachable supertypes including own assertions;
  algorithm permits cyclic subclass links but does not infer entity
  equality. Shortest inheritance proof path selected by ascending
  initial type and successor order. Report sorted entities/types with
  path and disjoint pairs where both types inherited, proof paths in
  each violation. No inferred type beyond explicit graph; unsupplied
  entity/ontology truth unknown.
- **audit_temporal_exclusive_relation_fact_conflicts_int**: facts≤128
  {subject,predicate,object,start,end,source}; signed start<end, half-open
  [start,end), source exact caller label. Distinct selected exclusive
  predicates≤32. Every input pair with same subject/predicate and
  different object under selected predicate conflicts iff intervals
  overlap with positive width. Return ordinals, exact overlap start/end
  and both declared sources. Input duplicate facts allowed as evidence;
  same object overlapping not a conflict, touching boundaries allowed.
  No source precedence, inferred effective date, open-ended interval or
  real-world consistency claim.

## Conjunctive relation patterns

Pattern row exactly {subject,predicate,object}; predicate fixed string,
endpoints closed {var:name} or {const:label}, 1..8 patterns and ≤8 distinct
variables per set. Variables are separate from constant namespace,
repeated variable must bind same value. Predicates cannot be variables.
No negation, optional pattern, generated constants or implicit closure.

- **join_conjunctive_relation_patterns**: exact matching of all patterns
  against supplied distinct triples. Enumerate input triple ordinal
  tuples in pattern order, repeated fact use permitted, enforce shared
  variables and constants. Return binding map and supporting triple
  ordinal tuple for each match, cap4096 matches/250,000 search calls.
  No data source lookup or inferred binding.
- **find_conjunctive_pattern_homomorphism**: source and target abstract
  patterns; search mapping from each source variable to target endpoint
  term (variable or constant), source constants fixed as constants.
  Each source pattern must map to an identical target pattern; repeated
  target pattern use permitted. Return first witness target ordinal tuple
  in source order and source-variable→target-term mapping or null
  if none, cap250,000 calls. This is syntactic relational homomorphism,
  not general query containment under external constraints, RDF ontology
  entailment or semantic equivalence.
