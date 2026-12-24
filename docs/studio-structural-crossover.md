# Structural crossover in Studio

Compose → Tools → **Скрещивание двух формул по атомам** creates one
unscored candidate from explicitly selected reviewed parents. It does not
execute, evaluate, choose a winner, modify the current editor or promote a
formula. Use the existing manual import and Budgeted Lab afterwards.

1. Download the two editable synthetic examples, or select your own flat
   text/JSON formula files. Each file is at most 256 KiB and each parent/child
   has at most 32 reachable steps. Independently review and record both exact
   file SHA-256 and compiled plan SHA-256 (native `contract-text`/`contract`,
   or reviewed Studio Inspect). The local hash button reads the selected
   files locally and sends nothing; a digest does not prove provenance.
2. Enter both sets of reviewed pins, then explicitly inspect the parents.
   Selected exact bytes are sent only to the local Studio. The native gate
   checks flat capability-free pure plans, exact versions, no controls or
   explicit dependencies, full reachability and both exact plan pins. The
   typed metadata shows each step, its dependencies and each step-backed
   output's required input types, without literal values. The common allowlist
   is the sorted union of actual operation keys from both parents, not the
   whole catalog. Review it and explicitly acknowledge before continuing.
3. Choose a receiver target and a donor output of the same kind. Bind every
   consumed donor input explicitly to an exactly typed receiver input or
   permitted receiver step. Target and its descendants cannot be bindings;
   a valid independent sibling is allowed. No conversion or implicit bind.
4. Explicitly build the exact request, review its complete JSON and record
   its SHA-256. Enter that verified request pin, then prepare the child.
   The request is at most 32 KiB; the full serialized Studio envelope is at
   most 1 MiB. The native gate recompiles the parents and child. The two
   independently bounded compile-only phases check cancellation at explicit
   boundaries; synchronous compilation is not immediately interruptible.
5. Inspect exact child JSON, graph lineage and plan/source SHA-256. Download
   child, request and lineage report separately. A removed target means its
   old implementation was replaced; that ID is reused by the imported root.
   Unrelated donor branches are excluded. Independent receiver branch
   structure remains intact, but a failure or budget exhaustion can prevent
   a result. This is an unscored proposal and not proof of equivalence,
   quality, profitability, safety or compatibility.
6. To edit or run later, explicitly import the downloaded child through the
   existing editor confirmation. Raw import applies decoded UTF-8 text; the
   editor may normalize BOM/CRLF, so arbitrary file byte identity is not
   asserted. The downloaded canonical child remains exact (LF, no BOM).
   To evaluate it, separately select the child
   file and independently authored validation/holdout data in Budgeted Lab.
   Studio never opens evaluation data in the crossover panel.

For the [synthetic example](../examples/structural-crossover/README.md),
replace `target` with donor output `result`, binding `u` to `steps.cross_1`
and `v` to `inputs.x`. Imported IDs are a→cross_2, b→cross_3, root→target;
retained cross_1/keep/main, removed obsolete/target, excluded unrelated.
These are structural expectations. If explicitly invoked later on `x=2`,
the example should return result18 and independent10 (old receiver21/10).
The compiler's hash alone does not assert these values. Do not include
credentials/private data in formulas. No external/network effects are run.
