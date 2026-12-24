# Synthetic ingestion reconciliation lab

Inspect formula.loom, edit the structured input.json, then explicitly run.
The sample is fabricated. It renames a stable field ID, leaves null and
false distinct, inserts a reader default, retracts repeated rows, applies
a signed join cross term, retracts an outer null extension, updates extrema
after deletion, adjusts projected support and top-k, detects committed range
gaps/overlap, replays two saved before-image transactions and reconciles
declared source mass exactly.

    atomloom run-text examples/ingestion-wave104/formula.loom --input examples/ingestion-wave104/input.json
    atomloom run examples/ingestion-wave104/formula.json --input examples/ingestion-wave104/input.json
    python3 examples/ingestion-wave104/check.py --oracle-only

Exact synthetic expected result is in expected.json: group1 minimum 3→9;
inner join retracts4 copies and adds6 copies for changed pairs; the commit
audit finds uncovered ranges and overlapping coverage; replay leaves
record b; retained contribution totals14 exactly. The Python oracle
expands small bag multiplicities, computes full before/after relations,
compares finite offset sets and enumerates source paths. It includes
114 generated positive reference cases and 11 native refusal fixtures.
Pass a locally built CLI path and its independently recorded SHA-256
instead of --oracle-only to compare both native DSLs. Source-only
preparation is not native verification. See docs/ingestion-wave104.md.
