# Budgeted experiment in Studio (local pure Lab)

Choose pinned JSON documents for 2–8 candidate formulas, a strict budgeted
experiment spec, the pinned scorer JSON and the validation JSON. Studio has three
manual steps: select on validation, check the independently retained artifact
pin, then choose and verify a separate held-out file. Selection accepts no
holdout bytes. Freeze does not execute. Verification opens the exact native
artifact and checks winner/scorer/holdout pins before decoding and executing the
held-out cases. It does not rerank, publish, modify the editor or promote a
winner. Native artifact opening uses its own bounded five-second compile-only
context. Cancellation is checked before held-out decoding/execution and
before returning the response; it does not immediately interrupt the
compile-only open inside that context. An ambiguous or no-selection report contains no artifact.

Counter ceilings determine eligibility *after* execution under existing
pure Lab runtime bounds. They measure candidate engine charges only, not
system time, memory or cost; they do not limit all experiment work. A matching
digest is not evidence of independent authorship, provenance or no peeking.
Retain it independently before accessing holdout data. Case fingerprints are
not anonymization.

This Studio profile accepts flat UTF-8 JSON formulas (neither portable bundles with named definitions nor DSL text) and
canonical padded Base64 for exact document bytes, up to the existing 1 MiB
serialized HTTP request and response limits. The Studio artifact cap is
384 KiB; use the native CLI/SDK for larger native artifacts. No global limit
is raised. Native spec/validation limits remain 32/256 KiB, and each formula
or scorer is at most 256 KiB. The browser also checks the actual serialized
request size. All data stays in the explicitly invoked local Studio request.

## Runnable synthetic example

Use these files from the public source checkout; they demonstrate a maintenance
sensor alert experiment, not real-life reliability or profit.

- `examples/budgeted-maintenance-lab/spec.json`
- `examples/scored-maintenance-lab/scorer.loom.json`
- `examples/scored-maintenance-lab/conservative.loom.json` (ID `conservative`)
- `examples/scored-maintenance-lab/restrictive.loom.json` (ID `restrictive`)
- `examples/scored-maintenance-lab/validation.json`
- Only after freezing: `examples/budgeted-maintenance-lab/holdout.json`

Compute or independently check local SHA-256 pins. Expected results from an
independent arithmetic oracle are conservative 38 points / 4 calls / 4
steps / 74 charged bytes, restrictive 31 / 4 / 4 / 78. The conservative
formula is the unique validation winner. Its held-out result is 29 points /
4 calls / 4 steps / 76 charged bytes and **not_passed** (floor 8 per case;
4 cases need 32). A failed holdout is a result, never a cue to select again
against the same held-out data.


## Reopen a saved artifact in another session

In Compose → Research Lab, open the separate “Продолжить сохранённый
эксперимент Lab с лимитами расходов” panel. Choose the exact saved artifact
and manually enter the independently retained SHA-256. The first button sends
only these two inputs to the closed, compile-only reopen action. Its bounded
16 KiB response exposes the native validated identity, minimum mean, and three
counter ceilings; it does not return the formula source or a holdout. Only
then does the second button permit choosing and checking the separately
pinned holdout. No validation data or candidate selection is needed, and no
editor input is modified. Changing the artifact/pin or leaving the panel
clears the receipt; changing the holdout invalidates a pending evaluation.
The same native Verify action independently reopens the artifact and checks
all pins before holdout decoding/execution. The detached digest is still a
caller trust decision, not evidence of historical provenance or non-peeking.
The actual synthetic example above should again yield 29/not_passed in this
fresh session.
