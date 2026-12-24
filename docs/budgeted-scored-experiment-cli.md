# Budgeted scored experiment CLI

Two new local native commands expose the separate budgeted-scored Lab
profile. They do not alter the existing scored experiment command or wire.
The focused native Lab and CLI tests, plus the standalone executable
synthetic maintenance oracle, passed. The evidence does not establish
validity of real-world data or outcomes.

## Validation selection

```sh
atomloom budgeted-scored-experiment-select spec.json validation.json \
  --scorer scorer.loom.json \
  --candidate candidate_a candidate-a.loom.json <candidate-a-sha256> \
  --candidate candidate_b candidate-b.loom.json <candidate-b-sha256> \
  --out frozen.json
```

The spec is a strict closed JSON object with exactly `experiment`,
`validation_budget` and `holdout_budget`. The nested experiment uses the
existing [scored spec](../examples/scored-maintenance-lab/spec.json),
including exact validation/holdout byte SHA-256, cutoff, candidate contract,
scorer raw/plan pins and score floors. Each budget requires these three
nonnegative exact integer JSON values (maximum 1099511627776 per field):

```json
{
  "native_calls": 100,
  "step_budget_used": 100,
  "output_byte_budget_used": 1048576
}
```

A decimal, exponent, null, missing/unknown field or out-of-range integer
is rejected. The post-execution ceilings govern eligibility only; they
are not a hard quota. All candidate/scorer files and validation are
bounded regular local files. Selection consumes no holdout file.
Candidates are compiled and evaluated under the registered pure-operation
gate. No external action is authorized by the command.

Output is one JSON object and no case values. For a unique eligible
nondominated winner:

```json
{
  "schema": 1,
  "selection": {
    "status": "selected",
    "cases": 2,
    "winner": "candidate_a",
    "frontier": ["candidate_a"],
    "scores": [
      {
        "id": "candidate_a",
        "sha256": "<candidate raw-byte SHA-256>",
        "plan_sha256": "<compiled plan SHA-256>",
        "total_score": 20,
        "scored": 2,
        "failed": 0,
        "counters": {
          "native_calls": 0,
          "step_budget_used": 0,
          "output_byte_budget_used": 24
        }
      }
    ]
  },
  "artifact_sha256": "<frozen artifact exact-byte SHA-256>"
}
```

The example shows one score row for brevity: actual successful selection
includes at least two candidate rows in sorted ID order. A failed workload
omits the counters. A tie/tradeoff (`ambiguous`) or no eligible candidate
(`no_selection`) returns only schema and selection, omits winner and
artifact SHA, and creates no artifact. If a selected artifact is published,
the existing native no-replace publication primitive is used; an existing
output path is not overwritten. Publication happens only after successful
selection. CLI errors return nonzero with a bounded error envelope on
stderr and no stdout result.

## Verify held-out data separately

```sh
atomloom budgeted-scored-experiment-verify frozen.json \
  <independently-retained-artifact-sha256> holdout.json
```

Before reading the holdout file, the CLI opens the exact pinned artifact.
Retain the trusted emitted artifact digest independently before any holdout
access; do not recompute a replacement digest after looking at holdout.
The artifact is not proof of dataset provenance, independent authorship,
anti-peeking or anonymization. Verify executes only the pinned winner and
scorer after split/ID/family/input/cutoff checks; it does not rerank or
promote. Its JSON object contains `status` (passed/not_passed), `winner`,
`plan_sha256`, `scorer_plan_sha256`, `artifact_sha256`,
`holdout_sha256`, `cases`, `total_score`, `scored`, `failed`,
and optionally the comparable `counters`. A completed over-budget
holdout remains not_passed with its comparable counters.

The focused test uses only synthetic integer inputs and verifies exact
canonical output charges with an independent arithmetic oracle, candidate
permutation, no holdout before artifact pin, no-overwrite, no-selection and
ambiguous abstention, whole malformed budget refusals, stale pins and
cancellation. It does not imply real-data validity.
