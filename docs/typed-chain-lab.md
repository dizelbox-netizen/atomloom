# Typed chain laboratory

These two offline commands implement bounded program synthesis for pure, unary
atoms. A chain has one named input (`value`) and one output (`result`). The
search is deterministic, shortest-first, typed, and limited to 24 examples per
split, 6 steps, 128 allowed operations, 1,024 candidate states and 15 seconds.
It calls neither an LLM nor network, file or side-effect atoms.

```sh
atomloom synthesize-chain goal.json --train train.json --validation validation.json --out frozen.json
atomloom verify-chain frozen.json --sha256 DIGEST_FROM_SYNTHESIS --holdout holdout.json
```

A goal is one JSON object, for example:

```json
{"input":"string","output":"string","allow":["text.trim@1.0.0","encoding.base64_decode@1.0.0"],"max_depth":3,"max_candidates":64}
```

Each split is a JSON array with these exact case fields:

```json
[{"case_id":"example-1","family":"family-a","input":{"value":"IGFscGhhIA=="},"expected":{"result":"alpha"}}]
```

Train and validation both inform selection and are not independent evidence.
Keep the holdout accessible only to the evaluator. Pin the synthesis report's
SHA-256 separately before making the holdout available. Verification checks the
pin and reconstructs the exact pure plan from the declared catalog **before**
opening the holdout path. Reusing any case ID, family, or exact input across
splits fails even when the other identifiers differ. IDs must also be unique
within each split. A wrong answer produces a scored report with `passed:false`
(exit 0); an unreadable/incompatible artifact or an invalid/leaking split
produces a command error (nonzero).

Freeze v1 writes a new file atomically (requires filesystem hard-link support)
and cannot overwrite a previous freeze. It binds goal, pure operation
declarations, plan, split digests and counts, and split identity fingerprints.
It contains no raw case input, expectation, ID or family. Hashes may still leak
low-entropy values by guessing; keep sensitive artifacts private. The pinned
digest authenticates the artifact only if recorded via a trusted channel. For
cross-build reproducibility retain the same trusted engine binary or independently
pin its digest; the catalog hash identifies operation declarations, not handler
machine code. Timings in reports are diagnostic and need not repeat.

