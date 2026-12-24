# Relational schema and data-contract diagnostics (exact)

A relation's schema can be designed from **declared functional dependencies**
(FDs), separately from observations. These pure atoms do not inspect a real
SQL database, assert that a declared dependency is true, or perform migrations.
A supplied row relation is a distinct finite set of exact decoded scalar tuples
(`null`, bool, int64, string; literal null, not SQL three-valued logic). No
claims about other records or future data follow from a finite audit.

All inputs have closed top-level schemas; fields are distinct nonempty decoded
strings (up to 256 UTF-8 bytes, U+FFFD rejected for field names). 1–12 fields,
0–128 singleton-RHS rules `{lhs:[field,...],rhs:field}` including empty lhs;
reject duplicate rules modulo lhs order, duplicate attributes and unknown
fields. Components are nonempty field subsets, 1–16 distinct components,
union exactly all fields. Set outputs use original declared field order. Mask
order means increasing subset cardinality then numeric bitmask with fields in
supplied order. No partial results on limits, canceled work or malformed input;
wire input/output ≤1 MiB. All FDs use exact finite closure, no numeric rounding.

* `schema.enumerate_candidate_keys_fd(fields,rules)` → `{keys,prime_fields}`:
  exhaustive inclusion-minimal superkeys, ordered by mask order. Empty key
  can be real; prime fields are union of keys. Different from finding keys
  on an observed finite table.
* `schema.audit_normal_forms_fd(fields,rules)` → candidate keys, prime fields,
  2NF/3NF/BCNF booleans and first violating witnesses (null if none). Assumes
  1NF atomic relation. 2NF: nonprime attribute implied by a proper subset of
  a candidate key, first key/subset mask order then RHS field order. 3NF:
  nontrivial implied FD with nonsuperkey lhs and nonprime RHS. BCNF:
  nontrivial implied FD with nonsuperkey lhs. Both enumerate all subsets, not
  only the declared rules, first lhs mask then RHS field order.
* `schema.project_fd_minimal_determinants(fields,rules,selected)` → records of
  all inclusion-minimal nontrivial singleton RHS determinants on the selected
  subset, including dependencies implied through unselected attributes.
  LHS mask order then RHS field order; up to 2048 output rules, full refusal
  above cap. This is a complete projected implication basis, not necessarily
  an irredundant or minimum-size cover.
* `schema.audit_lossless_fd_decomposition(fields,rules,components)` →
  `{lossless,witness_component,merges}`. Classical FD tableau chase: each
  component row has column-distinguished symbols for included attributes and
  fresh absent symbols; repeatedly identify RHS labels of row pairs agreeing
  on lhs, choosing distinguished representative if present. Rows in supplied
  component order/rules in supplied order, `merges` number of successful
  identifications, witness first zero-based all-distinguished row or null.
  Tests universal losslessness under **only those FDs**, not the finite data.
* `schema.audit_fd_dependency_preservation(fields,rules,components)` →
  `{preserved,rules:[{rule_ordinal,preserved,reachable}]}` in declared rule
  order. For each lhs iterate union of `(current∩component)+ ∩ component`
  until stable. Equivalent to implication by union of projected dependencies;
  reports preservation of every supplied FD, not proof that FDs are valid.
* `schema.decompose_bcnf_fd(fields,rules)` → `{components,splits}` using first
  nontrivial violation in mask order under projected FD closure. Split S into
  X+∩S and S minus its nontrivial dependents; recurse left then right, dedup
  identical components, ≤32 split records/16 leaves or refusal. Every leaf
  is BCNF and decomposition lossless under FDs; not guaranteed dependency
  preserving, minimum-size or otherwise optimal. Audit separately.
* `schema.synthesize_3nf_fd(fields,rules)` → `{components,cover,added_key_component}`.
  Deterministic singleton minimal cover: sort by lhs numeric mask/rhs bit,
  remove extraneous lhs attributes using closure, remove redundant rules,
  sort again; group equal lhs with its RHS, discard duplicate/proper subset
  components, sort masks and append first candidate key if no relation
  contains a key. Standard dependency-preserving lossless 3NF synthesis
  under declared FDs, not a best or unique schema. ≤16 components or refusal.
* `records.audit_multivalued_dependency(fields,rows,determinant,dependent)` →
  finite `{satisfied,source_distinct_count,required_distinct_count,missing_count,missing_witness}`.
  Exact closed rows ≤256 of declared scalar fields. X and Y disjoint, Y and
  remaining Z nonempty, X may be empty. For each X group compare Y×Z size to
  count of distinct observed tuples. First missing tuple by lexicographic
  canonical JSON tuple group/Y/Z encoding, or null. This is empirical X→→Y,
  not symbolic fourth-normal-form proof.
* `records.audit_join_dependency(fields,rows,components)` →
  `{lossless,source_distinct_count,join_distinct_count,spurious_count,spurious_witness}`.
  Finite n-way natural join of exact projection sets (including null literal).
  Projection rows sorted by canonical JSON tuple encoding; join components in
  supplied order, indexed by shared declared fields. Bound every intermediate
  to 32,768 tuples (no truncation); first spurious complete tuple in traversal
  order or null. Equality proves only supplied finite set equals its join, not
  universal losslessness or preservation of multiplicity.

Example: [editable order schema and finite parity relation](../examples/relational-schema-wave58/).
