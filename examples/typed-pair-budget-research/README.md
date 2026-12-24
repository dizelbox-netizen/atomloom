# Search a typed formula for a listing comparison budget

This is an editable research lab for planning a small computation before
running it. Think of a registry of saved listings with repeated source IDs:
how large is a naive ordered all-pairs comparison after removing duplicates?
The sample uses invented records, no real listings, browser, database or
external requests. The search never calls the proposed operations.

Open `formula.loom` or `formula.json` and `input.json` in Studio. Inspect
the 18 visible steps and 11 typed output ports. Explicit Preview evaluates
the finite abstract search only. This draft is a manual Workspace example,
not an automatically opened or executed Gallery item.

## A single declared search model

The labels below correspond to actual stock atom names, but the roles
are user-supplied symbolic types. They are intentionally more specific
than real runtime kinds. Operation costs are fictional planning weights,
not runtime, memory, API, or accuracy measurements.

| Abstract operation label | Ordered input roles | Output role | Weight |
| --- | --- | --- | ---: |
| records.unique_by | RawRows, Key, Policy | UniqueRows | 3 |
| records.count | UniqueRows | Count | 1 |
| records.count_distinct | RawRows, Key | Count | 5 |
| integer.multiply | Count, Count | PairBudget | 1 |

Initially only RawRows and Policy are declared. PairBudget cannot be
derived. The missing-source search chooses Key (weight 1), not an
already-computed Count (weight 9). Its actual output feeds the new source
set and closure, tree, shared construction and tree-count search. The
source types represent abstract capabilities, not concrete values,
access permission, or an instruction to fetch data.

With the declared weights and an 11-node limit, the best tree repeats
unique_by→count twice before multiply: weight 9, 11 nodes including
source leaves. The best shared-type construction is
unique_by→count→multiply, weight 5. Within the finite syntax model there
are four target trees: one of size 7, two of size 9, one of size 11.
Closure can discover Count sooner through the direct count_distinct
label, but does not rank cost. Keep the single target and the targets
list aligned to compare the same goal. The shared model assumes one
reusable witness per type; it does not ensure equal real values.

The second branch takes a separately authored abstract five-step graph
with duplicate unique_by and count nodes. Exact structural sharing
produces three steps, weight 9→5. Its actual normalized inputs, steps
and outputs feed mutation and cut inspection. The typed mutation of
count suggests count_distinct(RawRows, Key), local weight increase 4.
The selected cut has three input roles and one Count output, used twice
by multiply. A type-compatible alternative is not proof of semantic
equivalence: the duplicate policy can change refusal behavior, the
labels have not been resolved against a runtime registry, and a
different model or weights can change all these outcomes.

## Manually author and run a separate candidate

The search output is abstract JSON; it is **not** a compiled AtomLoom
formula. The supplied `candidate.loom` and `candidate.json` are separate,
manually authored stock formulas with real versions and named ports,
chosen to illustrate mapping the shared witness. Review and Inspect
them separately using `candidate-input.json`.

The correspondence is explicit: RawRows→rows (records), Key→key
(string), Policy→policy (string), UniqueRows→rows (records),
Count→left/right (int64). The actual unique_by, count and multiply
atoms produce three unique rows from four supplied rows, unique_count=3,
pair_upper_bound=9. This is a count of possible ordered comparisons,
including self-pairs and reversed duplicates; it is neither real
matching nor measured computation time. Changing the duplicate policy
to error makes this exact fixture refuse.

## Independent proof

The source-only Python reference enumerates all small ordered trees,
source subsets, possible construction sequences and typed rebinding
choices. It uses recursively expanded expression fingerprints and direct
edge/path inspection to check sharing and cut. It also computes the
separate candidate using a plain Python index. Both complete independent
expected outputs passed. Five search adverse cases and one candidate
adverse case refuse in the reference. Native dual-DSL checks remain pending.

```sh
python3 examples/typed-pair-budget-research/check.py --oracle-only
atomloom run-text examples/typed-pair-budget-research/formula.loom --input examples/typed-pair-budget-research/input.json
atomloom run examples/typed-pair-budget-research/candidate.json --input examples/typed-pair-budget-research/candidate-input.json
python3 examples/typed-pair-budget-research/check.py /absolute/path/to/atomloom <exact-sha256>
```

The last command compares both DSLs against the independent expected
objects and checks whole refusal without partial output for each adverse
input. See [finite synthesis contracts](../../docs/synthesis-wave107.md).
