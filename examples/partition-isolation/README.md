# Audit overlap across research partitions

This offline example checks a split you already declared. It does not create or
repair a split. All four rows are fictional.

In the training partition, the second row links `a:x` to `a:y`. That connects
the first training row to the third row in holdout, although those two rows share
no direct identity. The fourth row uses `b:x`, a different namespace, and
remains separate. The declared future partition is empty.

With a CLI that includes `quality.audit_partition_isolation@1.0.0`:

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input.json
```

Both forms should match `expected.json`: two components, one spanning
partitions, and three affected rows. The witness shows only one-based row and
partition ordinals. A `witness_limit` of zero hides witnesses without changing
counts. Neither a clean report nor an empty cohort proves independence or
rules out links the input did not declare.
