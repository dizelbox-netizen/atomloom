# Synthetic saved DOM extraction quality lab

Inspect formula.loom and input.json. This example uses caller-supplied
structured tree rows instead of hidden site-specific extractors. The
nearest-owner field-binding result flows through object.get_records
directly to cardinality and uniqueness audit, exposing nested-card
ownership and duplicate title evidence.

    atomloom run-text examples/dom-wave106/formula.loom --input examples/dom-wave106/input.json
    atomloom run examples/dom-wave106/formula.json --input examples/dom-wave106/input.json
    python3 examples/dom-wave106/check.py --oracle-only

Expected synthetic findings: selected field owners 1,3,5 and unowned null;
repeated sibling shape div(span()); one supplied predicate separates
labeled card nodes; no unique role anchor so fallback root path; saved
identity b changes parent; card title Beta appears under two owners;
image descriptor 800 chosen for slot360×DPR2, a supplied width mismatch;
pagination cycle p1/p2 with missing target; hierarchical header reorder
and absent new column; normalized inline Hello🌟 spans two saved text
runs with code-point mapping. Nothing is fetched.

The Python checker independently evaluates 116 generated positive
references and includes 11 native refusal cases; pass a locally built CLI
path and independently recorded SHA-256 instead of --oracle-only to test
both native DSLs. Source-only preparation does not prove native execution.
See docs/dom-wave106.md for contracts.
