# Synthetic declared relation research lab

Inspect formula.loom and input.json; all entity labels, types, predicates,
rules and evidence are fabricated. This is pure finite reasoning about
declared graph structure, not real entity identification or factual truth.

    atomloom run-text examples/knowledge-wave110/formula.loom --input examples/knowledge-wave110/input.json
    atomloom run examples/knowledge-wave110/formula.json --input examples/knowledge-wave110/input.json
    python3 examples/knowledge-wave110/check.py --oracle-only

Expected fixture: type/cardinality violations; labeled path a→c→d
supported by base ordinals2,3; derived a r d with explicit premises;
equivalence declaration collapses a/b/c and conflicts with declared
a≠c; subclass Child→Parent→Top conflicts with asserted Other; two
overlapping exclusive-object pairs. The target a r d has two minimal
supports [2,3] and [0,1,3]. A deletion-minimal inconsistency core is [2],
whereas minimum repair of both forbidden conclusions removes [0,2].
Conjunctive join yields two binding/witness rows and pattern
homomorphism maps x→constant a, y→target variable u. No real removal or
action is performed.

Independent Python enumerates premise combinations, relation paths,
connected equivalence classes, simple inheritance witnesses, all base
subsets and pattern bindings. 115 generated positive references,
11 native refusal fixtures. Pass a locally built CLI path and independently
recorded SHA-256 instead of --oracle-only to compare both native DSLs.
Source-only preparation is not native verification. See docs/knowledge-wave110.md.
