# Two-source registry: saved schema change and before-image replay

This is an editable synthetic research workflow, not a scraper. A and B
are fictional saved partitions; the price unit is an artificial tick.
No actual listings, network, database, files outside the supplied input,
sales status, or freshness are inferred.

Open `formula.loom` (or equivalent `formula.json`) and `input.json` in
AtomLoom Studio. **Inspect** first to see 33 explicit typed steps and 14
output ports. Then choose **Preview** manually. This source-only example
has no managed gallery registration; paste or load it into the editor.

## First run: schema migration and three recorded changes

- Old field IDs 1, 2 and 5 retain identity while names change from
  listing_id, revision and asking to id, version and price.
- The new unit has an explicit required default `synthetic_tick`.
  The old required format_tag retires. Old-to-new compatibility is true;
  the reverse is false. The actual migration feeds replay directly.
- Partition coverage checks declared committed offset intervals; only the
  committed transaction IDs are compared with the submitted CDC IDs.
  Missing, overlapping or contradictory declared coverage refuses the
  whole formula. This does **not** bind payloads to actual offsets,
  verify source identity, or authenticate a transaction.
- A:1 changes 100→90, version 1→2. A:2 has an exact before-image and
  explicit absent after-image, so it leaves the saved registry. B:3
  arrives at 200, version 1. B:1 and B:2 are carried unchanged. Lack of
  a supplied event never implies disappearance or sale.
- The state contains A:1, B:1, B:2, B:3. Group A total becomes 90;
  B total becomes 440. House-2 leaves projected support; house-4 enters.
  House-1 remains supported by two separate source IDs. No inferred
  cross-source identity merge occurs. Top-two and source-label view
  changes are calculated from the same computed signed row delta.
  B has no supplied source-label metadata; its outer join is null.

## Second run: continue the same registry

Use `input-next.json`; its previous field is exactly the first
expected output's registry. No manual data correction or hidden
transform occurs between the fixtures. The writer schema is now the
previous reader schema. B:2 changes 130→125 with a correct version
increment; B:3 is explicitly removed. A's declared interval is empty.
The registry becomes A:1, B:1, B:2. A:1 and B:1 are net unchanged, not
fresh observations.

A successful representation is a pure computed result. It is not an
automatic persistence instruction or proof of a real external commit.
The transaction replay validates exact images and versions sequentially;
the final flattened active registry is checked against the new schema
before calculating views. Intermediate event payloads are not individually
schema-audited by this formula. Caller-supplied IDs are authoritative for
this model; label records are saved descriptive metadata only.

## Verify independently

The two independent expected JSON files expose complete, structured
outputs. The Python reference enumerates only tiny synthetic intervals,
replays a separate plain mapping, and recomputes view differences from
whole before/after sets. It checks six adverse inputs: missing offset
coverage, unmatched declaration, stale before-image, wrong version,
invalid price type, incompatible schema. The independent reference has
passed; native DSL and browser execution are pending.

```sh
python3 examples/synthetic-registry-cdc-lab/check.py --oracle-only
atomloom run-text examples/synthetic-registry-cdc-lab/formula.loom --input examples/synthetic-registry-cdc-lab/input.json
atomloom run examples/synthetic-registry-cdc-lab/formula.json --input examples/synthetic-registry-cdc-lab/input-next.json
python3 examples/synthetic-registry-cdc-lab/check.py /absolute/path/to/atomloom <exact-sha256>
```

The last command verifies both DSL forms against the two independent
expected objects and confirms that all six adverse cases refuse without
partial outputs. See the stock atom contracts in
[`docs/ingestion-wave104.md`](../../docs/ingestion-wave104.md).
