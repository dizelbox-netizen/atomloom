# Find repeated shapes in offline traces

Suggested reusable procedures begin with repeated **operation sequences**,
not recorded payloads. `mine-trace-motifs` accepts a local JSON goal and an
array of trace shapes. A trace shape contains only `case_id`, `family` and
`operations`, a list of exact pure native operation versions. Unknown versions,
operations with effects or capabilities, and extra input fields are rejected.

The miner looks for contiguous runs of 2–8 operations. One trace counts at
most once toward each motif, even when the sequence repeats within it.
Results must meet separate minimums for distinct traces and families.
Recommendations rank descending by family count, trace count and length, then
lexicographically by operation list. Output contains only operation lists and
aggregate counts, never individual IDs, families or payloads.

```sh
go run ./cmd/atomloom mine-trace-motifs examples/trace-motifs/goal.json examples/trace-motifs/traces.json
```

The synthetic fixture finds trimming followed by counting as the most
common motif: four distinct traces across three families. The repeat within
one trace does not increase support. A motif has no variable bindings or
result contract, is not an executable formula, and is never automatically
run or promoted. Use separately approved and tested authoring to turn it
into a working procedure.

## Lift agreed references into a draft

`infer-trace-draft` is a separate offline command. Provide a typed contract,
at least three trace shapes from different families with the same explicit
input, step and output references, and a separate holdout. The traces
contain no observed argument values or literals. The resulting formula is
checked against the contract and holdout, and it remains an unpromoted draft.

```sh
p=examples/reference-draft
go run ./cmd/atomloom infer-trace-draft "$p/contract.json" "$p/traces.json" "$p/holdout.json"
```

The example creates a pure trim-and-count formula. All binding edges must
agree; equal observed values are never treated as evidence of lineage.
An unsupported operation, malformed reference, conflicting trace, overlapping
source identity or wrong held-out result rejects the draft before any
promotion. Holdout here means explicitly supplied separate examples, not
a claim of statistical independence in live data.

The offline `scripts/check-local.sh` gate runs the built CLI against these
fixtures. It checks that renaming trace-local steps preserves the draft,
the emitted formula validates and executes on all three holdout cases,
and changing an expected result rejects the draft.

## Freeze before testing on fresh cases

`freeze-reference-draft` writes a local immutable candidate to a new path
after the first checks pass. Carry the returned SHA-256 digest separately.
`verify-reference-draft` checks that digest and the allowed catalog before
reading a separate set of cases. It rejects reused source or check IDs,
families and repeated check inputs. The artifact contains the symbolic
formula, typed contract and comparison digests, but not the raw check input
or expected values. Treat comparison digests as metadata, not anonymization.
The artifact does not authenticate its author and verification does not
promote or deploy it.

```sh
p=examples/reference-draft
atomloom freeze-reference-draft "$p/contract.json" "$p/traces.json" "$p/holdout.json" --out new-draft.json
atomloom verify-reference-draft new-draft.json "$trusted_sha256" "$p/fresh.json"
```

To reject source inputs even when their case ID and family are changed,
append `--source-cases source.json` after `--out new-draft.json`. Use the
same row shape as the check file, with exactly one source row matching
each trace's case ID and family. The frozen artifact keeps typed input
digests, not source values. Digests are not anonymization, and declared
source rows are not proof that a trace executed.


## Group typed shapes for human review without executing

```sh
p=examples/reference-worklist
atomloom review-traces "$p/contract.json" "$p/observations.json" "$p/options.json"
```

This command accepts a bounded corpus of synthetic symbolic observations.
It validates each successful or failed trace against the same exact
pure contract. Only caller-labeled successful cases support a candidate;
multiple cases from one family do not add distinct-family support.
Trace-local step names are normalized, but swapping named inputs or an
exact operation version produces a different group. A suggestion requires
at least three cases and three distinct families.

Results contain symbolic `review_only` documents, plan hashes and aggregate
counts, never original trace labels or observed values. A repeated family
is not independent evidence, and the command does not verify caller outcome
labels. It compiles candidates without executing operations, evaluating an
oracle, approving, or promoting anything. Validate any proposed formula
separately before adopting it.

## Learn from operations actually executed by the installed SDK

The [runtime procedural replay fixture](../examples/runtime-procedural-replay/replay.py)
executes a fixed synthetic procedure through two allowlisted Money atoms
and records their symbolic input and result references. Five native paths
complete, but one path produces a well-typed *wrong answer* and never
enters the worklist. Another path with reversed inputs passes where the
two amounts are equal; symbolic provenance keeps it separate and one
source family is insufficient to recommend it.

An explicit local review fixture pins the plan supported by three source
families. The runner freezes only that group, checks it against two
calibration cases, and afterwards reads and verifies two different fresh
cases. The installed SDK and native verifier agree on exact 64-bit
values. This fixture enforces typed input disjointness itself; the generic
symbolic worklist is not an input-value leakage detector. Nothing here
adopts, deploys, or sends a learned formula.
