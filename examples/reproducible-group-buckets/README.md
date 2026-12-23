# Stable group assignment for offline research

Two transparent pure operations assign a fictional subject group to a
numbered bucket then join the mapping back onto the original rows.
Repeated observations of the same supplied subject string receive the
same bucket, and reordering or adding rows cannot change an existing
assignment given identical namespace and bucket count. Group counts may
change. The input is entirely fictional.

Run either `atomloom run-text flow.loom --input input.json` or
`atomloom run flow.loom.json --input input.json`. The sample join uses the
existing left-join bounds (4,096 rows per side), narrower than the
standalone assignment atom.

These are deterministic buckets, not a randomized experiment, a balanced
split, proof of independence or leak-free holdout. The namespace is a
public caller-chosen identifier, not an authentication secret; changing
it does not guarantee different assignments. Define real dependency
groups before splitting and audit temporal/data leakage separately.
