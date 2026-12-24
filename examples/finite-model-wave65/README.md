# Saved finite-model verification laboratory

The editable 11-step formula explores a supplied labeled transition system,
a finite trace, generalized Büchi acceptance, periodic action fairness,
a reachability game, strong bisimulation, bounded Petri markings, and three
control-flow analyses. Actual CTL satisfying states feed the game target
array through a typed extraction; the same synthetic CFG data is shared by
liveness, reaching definitions and definite assignment.

Each conclusion applies only to the visible model and explicitly declared
semantics. No real software is executed, tested, interpreted or certified.

```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py /path/to/atomloom
python3 check.py --oracle-only
```

The independent Python checker uses direct finite path/suffix and relation
references, and exact execution-state enumeration for small CFG examples.
Go tests also compare all 512 three-vertex graph EF reachability cases
against a direct oracle. Native checking is separate from reference-only.
See [model contracts](../../docs/finite-model-wave65.md).
