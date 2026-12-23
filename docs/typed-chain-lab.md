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

## Generate typed literal-chain candidates before evaluation

The separate compile-only generator takes one dynamic input and a caller's
typed scalar literal pool. Literals are never inferred from experiment cases.

```sh
atomloom literal-chain-candidates goal.json --expect-goal SHA256_OF_EXACT_GOAL_BYTES
```

The closed schema-1 goal provides `input`, `output`, `allow`, `literals`,
`max_depth`, `max_states`, and `max_candidates`. Supply at most 12 exact
pure capability-free unary/binary operation versions, and 1–8 unique literals
of kind string, int64 or bool. Strings are valid UTF-8 up to 256 bytes;
the aggregate encoded literals fit 4 KiB and the goal fits 16 KiB.
Each edge consumes exactly one dynamic port; binary edges use one literal
in the other port, including both type-compatible orientations.

Candidates enumerate shortest-first by operation, dynamic port, literal
kind and canonical JSON. Backward type reachability prunes impossible paths.
Bounds are depth 1–3, states 1–4096 including the root and candidates 1–8.
A limit, cancellation or 15-second timeout refuses the whole report, not a
partial candidate set. Duplicate plan identities are removed; this is not
semantic equivalence. An empty candidate set is valid.

The response binds the exact goal-file SHA-256; its report contains schema,
catalog SHA-256, search states and candidates. Every candidate provides
ID, formula SHA-256, plan SHA-256, operations and the exact canonical formula
JSON as a string. The bounded response fits 64 KiB. Write that string unchanged
to retain its digest. The generator invokes no atom handlers, writes no files,
and confers no permissions. Literal values may be sensitive.

The caller may explicitly pass the saved candidates and independent cases to
`experiment-select`, then pin the selected artifact for `experiment-verify`
against a disjoint held-out set. The generator does not execute, select,
promote or deploy anything. [Example](../examples/literal-chain-lab/) shows
four synthetic getter candidates and exact signed integer boundaries.

### Generate in Studio

In the local Studio, choose «Собрать формулу» / the composition tools and
open «Сгенерировать варианты формул по типам». Paste/edit the schema-1 goal
or explicitly load the synthetic goal. Enter the independently reviewed
SHA-256, or compute a pin over the current UTF-8 textarea text (not the
original file before browser newline handling). Generate only after the pin
matches. The local authoring action transfers these exact bytes in strict
Base64; native parsing and compile-only generation apply unchanged limits.

Candidates are unscored, not ranked by experimental quality. Choose one to
view its exact JSON, operation sequence, formula hash and native plan hash;
the client checks the exact goal and formula byte digests. This trusts the
local native compiler for plan identity, not independent provenance. Open
in the editor only with explicit confirmation if replacing a workspace.
The input sample is deliberately `{}`; enter appropriate inputs, inspect
the formula and separately decide whether to preview. Opening, inspecting
and generating do not run atom handlers. Use existing independent Lab
evaluation for any comparative claim. A goal/pin/workspace change, close,
navigation or cancellation discards the candidate list and stale responses.

### Compare hypotheses in Studio (explicit three stages)

Generate the synthetic goal and select candidates 3 and 4 (the two getter +
parse plans) in «Сравнить гипотезы на сохранённых тестах». The example files
live in `examples/literal-chain-lab/studio-experiment/`. Compute the SHA-256
of the exact spec file independently, e.g. `sha256sum tie-spec.json`. Select
the corresponding validation file and explicitly compare. The tie is 2/2
each, so there is no selected artifact and the holdout chooser stays disabled.
Repeat with contrast-spec.json and contrast-validation.json: the supplied
labels discriminate these two hypotheses, 4/4 versus 2/4.

A single selected plan produces a pinned exact-byte artifact. You may save it,
but nothing opens or publishes automatically. Enter the artifact hash and
explicitly preflight its identity (no case execution); only then does Studio
enable the separately committed holdout file chooser. Verify explicitly
using holdout.json with its previously committed SHA. The result counts the
frozen winner only. It does not establish statistical independence or
generalization; the native checks enforce disjoint IDs/groups/exact inputs
and caller-supplied time cutoff. The synthetic boundary holdout has two cases.
Every file travels as exact UTF-8 bytes in canonical Base64, with its pin
checked; there is no file path, workspace input or implicit data coercion.
These examples are not trading results or a profit forecast.

The Studio actions send only the exact selected bytes to the local Studio for
that explicit stage. Artifact preflight is byte/plan-pin verification, not a
signer attestation, and the backend statelessly reopens it before verifying
any holdout. Cancellation discards late replies, not prior completed pure
computations; the existing compile-only OpenExperiment has its own bounded
context and may finish after the browser cancels.

## Multi-input literal-expression candidates

`atomloom literal-expression-candidates goal.json --expect-goal SHA256_OF_EXACT_GOAL_BYTES`
extends compile-only search to exactly two named typed inputs and one chosen
scalar from an explicit pool of 1–4 literals. The closed schema-1 goal
specifies `inputs`, `output`, `allow`, `literals`, `max_calls`, `max_states`,
`max_candidates`. Each tree must contain both named inputs and the chosen
literal. Repeated leaves are permitted, mixed literal values in a single
tree and arbitrary shared-node DAGs are not included. Literal types, bytes,
pure unary/binary allowlist and pin checks are the same as above. Bound the
calls to 1–3, total type-directed search states to 1–4096 across all literal
choices, unique candidates to 1–8, goal to 16 KiB and response to 64 KiB.
Unreachable cases consume no recursive search states. A state/output or
candidate cap refuses the whole report; no partial candidate list is
published. Empty sets are valid.

The native expression search reuses dependency masks with a private virtual
literal leaf, translated to an actual constant (never an external input).
Results are deterministic by call count, canonical literal, atom/port and
dependency traversal; identical plans are deduplicated. Every result is a
transparent editable canonical formula using only the two declared inputs.
No cases, oracle, handlers, file writes, promotion, or execution occur.
Use separate explicit experiment selection and held-out verification:
[example](../examples/literal-expression-lab/) demonstrates the eight
saved timestamp expressions, ambiguous equal-field validation and a
contrasting selection with exact signed offset results. The example is
synthetic evidence, not a claim of future accuracy or live monitoring.

Studio exposes both profiles in the same explicit Lab workflow. Choose
«Цепочка: один вход value» or «Выражение: два именованных входа» before
generating. A profile change preserves the current text but clears its pin,
candidate list, and experiment/holdout selections; explicitly edit or load
the appropriate example and re-pin. There is no fallback between schemas.

The expression profile displays both exact named input kinds, verified against
the compiled candidate documents, and the output kind required by the goal.
Use the example files in `examples/literal-expression-lab/` to compare all
eight candidates. The selection action regenerates the chosen profile and
requires exact formula and plan pins plus the spec's matching named input
map, result kind and atom allowlist, with no renaming/coercion. The same
explicit freeze/holdout steps apply only to the selected native plan. Equal
timestamps leave four tied and no artifact; contrast and the separately
pinned offset holdout illustrate signed +7200/-3600 seconds. These are
synthetic counts and exact values, not predictions or future accuracy.

## Export an unscored two-literal parameter grid

`int-literal-grid-candidates BASE.json --expect-base BASE_SHA256 --request REQUEST.json --expect-request REQUEST_SHA256`
is distinct from the existing audit and draft-from-audit commands. It
compiles every bounded candidate with no examples, calibration, handlers,
scores, winner or execution. The closed schema-1 request holds
`incumbent_plan`, exact `contract`, two `axes` (each `step`, `port`,
`values`) and `max_candidates`. The flat JSON base and request are independently
byte-pinned; invalid scalar escapes, non-exact integers and duplicate
keys are rejected. All permitted operations are pure and capability-free.
Controls/nested formulas and references in target slots are refused.

Axes are distinct authored int64 literal slots (including two different
ports in one step); supply 2–4 distinct signed values per axis, with the
Cartesian product no larger than the requested 1–8 cap. Both axes and
values sort canonically; exact tuple order and formula/plan hashes are
returned. Each candidate is compiled from a fresh canonical baseline clone
with only the two named bindings changed. No implicit baseline candidate:
it appears only if both values are explicitly supplied. Identical native
plans are deduplicated; conflicting document bytes for an identity refuse.

The base is limited to 256 KiB, request to 32 KiB, response to 64 KiB and
search to 15 seconds/context. Limits or cancellation refuse the entire
result rather than publishing some tuples. Exact formula JSON strings
remain unaltered to support the separate existing experiment selection
and pinned holdout verification. [Synthetic example](../examples/int-literal-grid-candidates/)
shows four affine calibration candidates, a tie, contrasting labels and
signed MinInt64/MaxInt64 output. No generalization or profit claim.

In Studio choose the third Lab profile «Сетка: два литерала формулы
редактора». Use a current inspected flat JSON formula (no automatic .loom
conversion), pin its bytes and plan, enter and pin the exact contract.
The explicit inventory only compiles the pure plan and lists eligible
authored int64 ports as exact decimal strings. Choose two distinct slots,
2–4 values per slot and no more than eight total combinations. Assemble
and separately pin the exact request. Generate only compiles the complete
grid; it does not evaluate, rank or open any candidate. Explicit opening
and the separate selected-hypothesis comparison/freeze/holdout workflow
reuse the existing editor and native experiment gates. The experiment
matches the exact regenerated grid, base/request pins and contract before
evaluating. See examples/int-literal-grid-candidates for fictional affine
calibration; no claims of future accuracy.
