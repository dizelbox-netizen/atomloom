# Deterministic record transformations

Six pure operations produce explicit dimension grids, merge sparse
fragments, materialize a bounded sequence, zip parallel arrays,
scatter sparse ordinal slots, and split intervals by irregular cuts.
Contracts are in record-joins.md. The independent synthetic oracle
uses both generated editable text DSL and canonical JSON DSL:
`python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.
No external data or persistent actions.
