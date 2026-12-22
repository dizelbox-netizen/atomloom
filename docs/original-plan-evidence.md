# Original plan: what the local evidence establishes

Evidence checkpoint: 2026-12-22, macOS arm64. This is a development
acceptance record, not a release declaration or an authorization to deploy.
The full local gate checked 462 registered native operations, 118 runnable
scenarios, 230 installed Python SDK tests and 6 assistant-preview tests.
The count excludes composed formulas, packs and host-only connectors.
Several focused example checks also run under the full local gate.

## Requirements reviewed

The original general and Go/Python implementation kits were reviewed,
including both master documents and stages AL00–AL12. The Go/Python kit
takes precedence for architecture: a standalone Go runtime and a Python
client of a versioned local process boundary; no Go module or thin Go
wrapper inside the downstream Python app. The original AL03 and AL08
inputs were compared byte-for-byte with their checked-in counterparts;
held-out fixtures were not used for selecting or adapting candidates.
This review covers the kits and available design discussions, not an
assertion that every earlier conversation message was recovered.

A [pinned validation-behavior audit](../examples/validation-behavior-audit/README.md)
separates equally scored formulas when their actual typed validation results
differ. Its observed agreement classes do not imply equivalence on new inputs,
and the audit does not select candidates or read holdout data.

The [two-history agreement formula](../examples/cutoff-source-agreement/README.md)
compares eligible observations at each decision cutoff, without exposing
the readings in the report. The
[calibration comparison](../examples/robust-calibration-slope/README.md)
compares exact least squares and median pairwise slopes. Both were tested
through editable Studio Workspaces and independent synthetic calculations.
These checks do not establish provenance or diagnose equipment.

## Product gates still open

| Original requirement | Local evidence | Acceptance still needed |
|---|---|---|
| AL09: Python can continue a durable execution | The [protocol 1 pure profile](protocol.md) stays unchanged. The new [opt-in pure prefix profile](pure-prefix-wire.md) and installed async SDK prove checked resume across separate subprocesses. An [original domain formula](../examples/assistant-prefix-restart/README.md) also recovers through a fresh Python host after a deliberately discarded committed response. A separate [opt-in stock CLI witness](../examples/worker-commit-reply-crash/README.md) observes a committed local result before killing its owned coordinator with the reply pipe full; a fresh process reads the same result and retry processes zero jobs. The [SQLite index Workspace](../examples/sqlite-index-audit/README.md) also matches the exact installed Python task-checkpoint flow. A separate [stock pure checkpoint witness](../examples/checkpoint-task-commit-reply-crash/README.md) verifies an observed commit survives termination of its own CLI process before a stdout reply. | External action/approval handoff, downstream host identity and real application lifecycle remain separate gates. |
| AL09–AL11: the actual downstream assistant uses the runtime | [Public integration examples and the installed client](sdk-smoke.md) prove the boundary with isolated fixtures. Studio exposes a visual formula editor and actual completion evidence. A [two-branch editable Workspace](../examples/studio-parallel-step-values/workspace.json) shows only the exact arguments and result of the selected atom after an explicit run; passive navigation does not execute the formula. This is a single-worker diagnostic, not a parallel timing test. A [public local fallback fixture](../examples/python-assistant-fallback/README.md) compares real legacy output with the pinned native calculation before deployment: only explicit disablement or confirmed pre-dispatch binary absence permits the separately authorized route. | Verify the downstream Python task, skill, trigger and UI paths on the same revision with authorized isolated fixtures; show normal fallback when disabled or the binary is missing. A public mock or an in-process ASGI demo is not deployment or a verified private integration. A [public trigger-to-skill example](../examples/python-trigger-skill/README.md) verifies in the installed Python SDK that a committed local event admits one reviewed pure job, changed plans are refused before local publication, and identical redelivery reuses the queued job without dispatching another. |
| AL10: expose a typed formula as a callable method | The [same-listing comparison](../examples/kirov-same-listing-photo-api/README.md) has one locked local JSON method and matching OpenAPI contract. One synthetic request compares the price and image bytes across two saved captures. The native CLI and real loopback HTTP are checked by the full gate; a separate test with the current installed SDK matched the exact result in sync and async calls. | No remote deployment, account access or live listing collection is verified. The method does not establish capture dates, current availability or a sale. |
| AL10: MCP integration | [One explicitly selected pure locked tool over bounded MCP stdio](../examples/locked-mcp-tool/README.md) is exercised by an independent subprocess client on macOS and in isolated Linux arm64 userspace, with exact typed results and stale startup pins refused. A separate [editable Studio workspace parity check](../examples/locked-mcp-studio/README.md) uses that exact same compiled plan and result. The [installed official TypeScript SDK check](../examples/locked-mcp-official-client/README.md) verifies the real one-tool stdio path and exact int64 via lossless text parsing; the ordinary JavaScript structured Number rounds it. A [separate string-wire fixture](../examples/locked-mcp-decimal-client/README.md) preserves both signed limits in ordinary structured content without changing the numeric tool. The [fixed two-tool profile](../examples/locked-mcp-pair/README.md) admits both locked pure routes before any reply; an independent installed official client also checked stable naming, hidden unselected routes, and atomic refusal of a changed second pin. | Downstream assistant integration, broader clients, approvals and authenticated connectors remain unverified. No network transport or full MCP conformance claim. |
| AL05–AL06: restart-safe trigger and verification lifecycle | [One-shot observation event](../examples/observation-event-audit/README.md), durable CLI, independent local claiming, [stock Worker retry exhaustion](../examples/queued-archive-retry/README.md), [pre-dispatch local event cancellation](event-wait.md), [exact local queue cancellation](worker.md#cancel-a-queued-job-by-exact-identity) and provider simulator acceptance cover distinct failure modes. The [explicit operator event-to-Worker bridge](../examples/event-to-worker-audit/README.md) reads a committed pure event result, checks its exact task binding, deliberately discards a committed local submission reply and recovers the matching job in a new process. A different task under the same job ID and plan is refused. The scripted run verifies one committed aggregate after concurrent coordinators and repeated deliveries on macOS and in Linux arm64 userspace. The separate Go integration test now combines these fixture formulas: it stops an owned worker process after pure computation but before commit, then verifies lease-bound recovery and one exact durable result. | This test does not crash the stock CLI deployment, prove atomicity between the two stores, or prove exactly-once external effects. [A read-only local projection](../examples/committed-worker-report/README.md) exposes just a reviewed typed field of a matched committed Worker result without re-running it. Recovery of real confirmed effects, hosted triggers and third-party integration remain open. |
| AL07–AL08: broad catalogue, portable workflows and independent evaluation | Six original scenario families have examples. Installed and browser checks establish many real pure operations, not the 5,000-atom target. Existing [paired review](draft-review.md) separates reviewed cases from fresh holdout. A [historical archive impact audit](../examples/historical-archive-impact/README.md) compares selected evidence across two supplied snapshots at fixed decision cutoffs; a deterministic synthetic oracle checks publication boundaries and provenance-only changes. It does not attest actual source availability. An [independent LibreOffice capture and separate CSV](../examples/xlsx-csv-reconcile/README.md#independent-libreoffice-capture) matched the frozen synthetic inventory oracle from Studio, native text and portable CLI, installed Python SDK, and a disposable Worker. No real inventory system was read or changed. | Add distinct, audited domain operations with typed contracts and runnable cases; independently authored unseen tasks and separate local capture acceptance. Report live provider coverage separately from parser, fixture and simulator results. |
| AL12: exact release candidate verified across supported environments | The [release checklist](implementation-checklist.md#local-build-evidence) distinguishes local execution, cross-compilation, container execution and unsigned packaging. | Re-run the release matrix on an explicitly accepted candidate. Strict JSON and both flat and bundle text DSL round trips have bounded fuzz passes. Native platforms where claimed still need acceptance. Resolve license/notice separately. Signing, distribution and private deployment require separate acceptance. |

A [fresh Python application result reader](../examples/asgi-checkpoint-result/README.md)
uses the installed async SDK to show a reviewed change count only after an
operator finishes a recovered public checkpoint. Wrong pins disclose no
result, and repeated reads leave the store unchanged. The example does not
open a listener or verify the downstream corporate deployment.

The [acknowledgement and verification test](verified-action-lifecycle.md)
uses an in-memory provider and a separate synthetic read. A confirmed
write alone does not expose a report; an unknown result stops before the
read. The fixture never performs an external action.

The [two-revision Worker replay](../examples/two-revision-worker-replay/README.md)
uses independently pinned synthetic inputs, one plan and two exact tasks. Its
comparison separates changes at a declared publication boundary from unchanged
pre-publication decisions and identifies provenance-only drift. Each read is
checked separately; this is not a cross-store transaction or live-source audit.

The [locked three-CSV route](../examples/three-csv-local-api/README.md)
exports the existing formula as one typed local API and verifies the
manifest, lock and contract against independent merge and conflict cases.
Request admission checks structure; execution still checks CSV headers
and row constraints. The optional loopback check verifies actual HTTP and
stops the temporary listener.

The [named formula reuse example](../examples/named-reuse-workspaces/README.md)
proves the same reviewed calculation and typed contract can be embedded in
two independently authored Workspaces. Both run in fresh CLI processes after
the temporary source packs are removed. This checks offline portability,
not browser editing or package publication.

The acceptance tables are intentionally evidence-based: a successful local
run, a passing fixture and a verified operator deployment are different
claims.
