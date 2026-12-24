# Studio: exact structured sample editing

A formula with a records, array, object or null input can now use the typed sample builder for its entire contract, including scalar and money fields. It displays each port as its own JSON fragment. The existing scalar-only builder remains unchanged.

1. Open a formula and choose **Inspect** to establish its exact compiled plan.
2. Open **Build typed sample inputs**. Begin with a valid complete sample JSON in the raw editor (e.g. the selected formula's example). Choose **Load structured values from JSON**.
3. Edit only the ports required. Every fragment is literal JSON, even strings, booleans, signed integers and money. Large signed values inside nested arrays and records stay exact. Other fields retain their original decoded values. No JavaScript numeric parse is used on these fragments.
4. Choose **Validate and apply structured sample**. The local Studio server validates the original sample and edited fragment types, recomposes the candidate, and validates the complete result. Review the explicit confirmation; declining keeps the raw sample and field edits unchanged. If the raw sample changes, Reload separately asks before discarding dirty fragment edits, even though the old pin has been invalidated.
5. **Preview** is separate. Loading, validation and Apply never execute a formula. After Apply, reload fields before another edit.

## Integrity and limits

Requests to the local same-origin /api/preview handler use a closed inert sample_fragments operation, execute:false, exact lowercase SHA-256 pins of current source UTF-8 bytes and raw sample UTF-8 bytes, and the separately compiled plan hash. Load supplies normalized per-port JSON strings; recompose supplies only changed named fragment strings, validates them with the engine's exact decoder, and returns a candidate string and its digest. The browser checks the response envelope and candidate digest; local editor revision, field-edit generation, source, sample and route checks discard stale responses before any confirmation or mutation. The server performs no execution, file access or workspace write. The user confirmation is the only point at which the client replaces the raw sample.

Input sample and composed candidate are at most 384 KiB UTF-8, each fragment at most 256 KiB, at most 64 ports, total fragment strings at most 384 KiB. The ordinary 256 KiB formula and 1 MiB request/response limits also apply to fully escaped transport. Compile and validation are bounded; cancellation is checked before and after compilation and before response. No execution occurs. A valid original sample is necessary; malformed/duplicate JSON keys, fractional or exponent integer syntax, integer overflow, invalid surrogate escapes, missing/wrong port types, unknown changed ports, stale pins and over-limit values are refused without applying anything. The raw outer request also rejects malformed Unicode scalar escapes only for this opt-in action, within its full 1 MiB body cap. A valid surrogate pair remains supported; the legacy engine decoder outside this opt-in path is unchanged. The complete-object depth boundary is enforced even when the standalone edited fragment would fit.

Untouched ports preserve **decoded JSON values**, not raw whitespace, key order or escape spelling. For example a valid surrogate pair may become its actual UTF-8 character, and original spaces may change on recomposition. All signed int64 values and nested null/boolean/string contents are preserved; invalid Unicode scalar escapes refuse rather than silently replace. If authored lexical spelling matters, retain the raw sample outside the structured editor.

## Verification

Source-only checks:

    node --check studio/assets/studio.js
    node scripts/smoke-studio-structured-sample.mjs studio/assets/studio.js

The isolated mock covers exact opaque fragments, explicit decline, delayed stale change/revert response, raw revision invalidation, dirty reload decline, deliberate Apply, no execute calls. Native Go test and actual isolated Chrome acceptance remain pending verified native build:

    go test ./studio -run TestStructuredSampleFragmentsExactInertAndPinned
    python3 scripts/smoke-studio-structured-sample-browser.py \
      --binary /absolute/path/to/verified/atomloom \
      --binary-sha256 <verified-binary-digest> --tree /absolute/path/to/exact/source-tree \
      --html-sha256 <verified-served-bootstrap-html-digest>

The browser checker starts its own random loopback-port Studio, isolated browser context, allows only owned local requests, checks served asset identities, and verifies mixed nested signed extrema, malformed refusal, decline and stale response with no hidden execution. Only the final deliberate Preview of an inert synthetic formula executes. The checker then compares the exact result text, selected-for-copy string and downloaded JSON bytes, including 9007199254740993 and nested Min/Max int64 tokens. A separately pinned stock sampling laboratory is then loaded, its weight-array field alone is edited, and a second explicit Preview must change the inclusion probabilities to 2/3 while preserving every other branch.
