# Saved transfer integrity and recovery lab

The 13-step formula illustrates three real typed dataflows in a synthetic
transfer scenario. It builds systematic erasure shards, extracts the actual
array, constructs and applies a checked splice to model two missing
shards, then recovers and verifies consistency. Exact Hamming code output
is extracted and decoded. A generated leaf proof contributes its siblings
to a check against the explicit reference root. The root is just a
synthetic fixture, not a real publisher trust assertion.

Two independent branches locate exact reused reference blocks in shifted
target bytes and produce deterministic content-defined chunk boundaries.
All inputs, exact output expectations and individual atoms are visible in
the editable formula.

```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py /path/to/atomloom
python3 check.py --oracle-only
```

The reference checker uses independent polynomial field multiplication
and small Cramer determinant solves, explicit bit-parity recomputation,
recursive Merkle proof construction, direct byte comparisons and direct
rolling-window hash recomputation. All combinations of one/two flips
are checked independently on representative words; Go tests also
exhaust two representative words. Native dual DSL checks select
representative corrections/refusals and erasure sets. No data is sent
or received, and no arbitrary-error correction or authentication claim
is made. See [exact contracts](../../docs/transfer-integrity-wave59.md).
