# Reuse an explicitly reviewed reference procedure

The source-bound trace-to-draft workflow already distinguishes successful
task outcomes from completed native calls, groups explicit symbolic wiring,
freezes the reviewed plan and verifies separate fresh cases. A Workspace
contains editable formula/source and sample only; it does not retain
verification lineage. A **reference-procedure capsule** is a separate
canonical candidate for reuse of the same verified pure plan, without a
model call or repeating the fresh oracle on every invocation.

## Prepare once, then record the exact digest

Use the existing schema-2 `freeze-reference-draft --source-cases` procedure.
Independently retain its raw artifact SHA-256 and reviewed semantic plan SHA,
then separately commit the exact fresh JSON bytes. Prepare the capsule:

```sh
atomloom reference-procedure-prepare frozen.json <reference-sha> fresh.json <fresh-sha> --expect-plan <plan-sha> --id example-procedure --version 1.0.0 > new-procedure.json
```

Use an explicitly new output filename; shell redirection may create an empty
file after refusal. The exact canonical schema-1 JSON is emitted without
added newline. It contains the raw nested canonical frozen reference (max
64 KiB), exact reference/plan/catalog/fresh hashes, declared procedure ID and
version, and number of successful fresh cases (2–64). The fresh file is
bounded at 1 MiB, and the outer capsule at 80 KiB. The fresh cases are read
only after the existing schema-2 plan/catalog gate passes, and the native
fresh verifier runs exactly once. No raw input/oracle rows or editor sample
are copied; source-input/exclusion fingerprints nested in the reference
are metadata and not anonymization.

Review the capsule and retain its SHA-256 separately. Matching a digest
checks bytes, not identity, historical execution or evidence authenticity.
A caller can construct arbitrary claims; the capsule is not a signature or
self-authenticating approval. Independently held pins and trust in the
review process remain essential. The current descriptor catalog is checked
on reopen, not implementation identity beyond that descriptor contract.
No registration, deployment or automatic selection is performed.

## Inspect, edit or explicitly run later

```sh
atomloom reference-procedure-inspect new-procedure.json --sha256 <capsule-sha> --expect-plan <plan-sha>
atomloom reference-procedure-workspace new-procedure.json --sha256 <capsule-sha> --expect-plan <plan-sha> --sample sample.json --expect-sample <sample-sha> > new.workspace.json
atomloom reference-procedure-run new-procedure.json --sha256 <capsule-sha> --expect-plan <plan-sha> --input input.json --expect-input <input-sha>
```

All commands require exact lower-case SHA-256 pins. They reopen the canonical
nested source-bound reference, validate the current allowed descriptors and
semantic plan, and refuse altered capsule/source/catalog/plan before opening
any sample or input file. Inspection returns typed inputs/outputs and the
exact editable formula document plus evidence metadata. Workspace applies
the existing compile/type/Preview size gate to a separately pinned sample
(max512KiB); no formula executes. Open any emitted Workspace explicitly in
Studio; editing it changes the plan and requires a new review. No hidden
fresh-file lookup or verification rerun.

Only the explicit run command reads the independently pinned input
(max256KiB), type-checks it, and executes the same pure plan with one worker,
1,024 steps, 1 MiB runtime byte budget and two-second execution timeout;
the versioned result receipt (max1MiB including output) includes ID/version,
capsule/plan/input identities and outputs. No claim that an unseen result
is correct without its own oracle, no actual external effect, no model,
no adoption/installation or background process. Any application routing
or downstream action still needs its own explicit reviewed permissions.

The independent synthetic installed-SDK acceptance in
`examples/runtime-procedural-replay/procedure-replay.py` begins with the
existing recorded Money trace fixture, prepares a separate capsule, removes
the temporary fresh copy, reopens an editable Workspace and explicitly
runs unseen signed-extreme input with exact expected output −2^63 minor
units. Wrong fresh oracle, altered digest/plan, malformed capsule and
input pin fail. The separate native spy test checks no handlers on
inspect or Workspace and only one explicit unseen invocation.
