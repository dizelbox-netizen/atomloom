# Original plan: what the local evidence establishes

Evidence checkpoint: 2026-12-23. This is a development acceptance record,
not a release declaration or an authorization to deploy.

The earlier full local gate (2026-12-22, macOS arm64) checked 462 registered
native operations, 118 runnable scenarios, 230 installed Python SDK tests
and 6 assistant-preview tests. A later isolated stock CLI checkpoint
verified 539 distinct versioned native operations; see the generated
[catalogue](catalog.md) for this tree's registered count. Focused Linux
native tests passed on the 539 checkpoint, and a separate macOS arm64
browser run verified the 535-operation development runtime. These are
different snapshots; the old full-gate totals are not a new full pass.
Native counts exclude composed formulas, packs and host-only connectors.
The 5,000-atom target and exact release matrix remain open.

Some earlier example README files are omitted from this public source
snapshot. Their links now open the corresponding retained public example
directory or the specific checker instead. The links do not by themselves
assert that all external inputs are included or that the earlier checks were
rerun. Historical evidence whose example is absent is explicitly marked;
related test links are not substitutes for the omitted fixture proof.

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

A [pinned validation-behavior audit](../examples/validation-behavior-audit/)
separates equally scored formulas when their actual typed validation results
differ. Its observed agreement classes do not imply equivalence on new inputs,
and the audit does not select candidates or read holdout data.

The [two-history agreement formula](../examples/cutoff-source-agreement/)
compares eligible observations at each decision cutoff, without exposing
the readings in the report. The
[calibration comparison](../examples/robust-calibration-slope/)
compares exact least squares and median pairwise slopes. Both were tested
through editable Studio Workspaces and independent synthetic calculations.
These checks do not establish provenance or diagnose equipment.

## Recent scoped implementation evidence

Recent independent checks add three specific capabilities to the plan:

- **Data reconciliation:** [source-field resolution](../examples/source-field-resolution/)
  uses explicit per-field source priorities and emits value provenance;
  strict key/field validation and conflicts are tested against an
  independent synthetic oracle. It does not determine the real-world
  identity or authority of either source.
- **Formula experimentation:** the [two-literal parameter grid](../examples/int-literal-grid-candidates/)
  compiles the user-selected literal slots of an authored JSON formula.
  A bounded grid is separate from evaluation, selection, and held-out
  replay. Native and isolated Studio client checks cover exact signed
  integers, stale pins, a tie that abstains and a distinct selected
  candidate. None of these checks establishes profitability or unseen
  generalization.
- **Retained data:** [property registry capacity](property-capacity.md)
  reads the bounded durable registry and reports its existing retention
  counters without altering it. Native and independent CLI checks cover
  exact capacity, a refused next import, and unchanged state. No live
  provider connection, automated collection, or indefinite retention is
  established.


| Capability | Verified public code and local fixture | Boundary |
|---|---|---|
| Local timed execution and Worker | [Atomic scheduled Worker admission](../examples/scheduled-worker-atomic/README.md) commits the pure slot and one queue job in a single private Store transaction. A separate [process-exit test](../jobs/queued_process_unix_test.go) observes pre-commit rollback and post-commit/lost-reply reopening, then an independent Worker completes the pinned job. [Queue consistency, collision and concurrent runner tests](../jobs/queued_test.go) reject without partial mutation. | Different from the existing two-store event bridge; not a remote daemon, cross-store atomicity, durable external approval or exactly-once external effects. The admission receipt is not current queue status or completion. |
| Typed session and temporal research | [Session audit](../examples/session-bucket-audit/README.md) distinguishes mixed, complete and absent fixed-clock slots from declared bounds/labels; [61-atom temporal split audit](../examples/temporal-split-audit/README.md) checks declared dependency windows, exact IDs and as-of chronology, with malformed roles and missing or late data refused or ineligible. [Three-atom paired sign test](../examples/paired-sign-test/README.md) counts direction and exact fair-sign probability, excluding ties. | Synthetic measurements only. No exchange calendar, market-data provenance, performance, independence or profitability guarantee. A true eligibility flag cannot detect undisclosed information or erroneous timestamps. |
| Historical Lab and visual authoring | [Historical Lab preflight/run tests](../studio/lab_historical_window_replay_test.go) verify pinned metadata without running cases and only explicit Run checks the supplied cases. Isolated browser QA at 516 displayed separate two-window 3×3 transition matrices and hid a delayed canceled result. [Managed fixture regression](../studio/managed_research_gallery_test.go) and [session test](../studio/managed_session_bucket_audit_gallery_test.go) show lazy selection, exact text/JSON plan identity, inert Inspect, valid edits and native result/refusal. | No automatic ranking promotion, provenance or general research independence. Browser checks are local development acceptance, not production deployment or proof that all formulas are editable. |
| Reusable data processing | [JSON terminal inventory](../examples/json-leaf-inventory/README.md) uses concrete escaped JSON Pointers with exact int64, null and empty containers. [Typed table alignment](../examples/typed-table-header-alignment/README.md) maps literal aliases globally, reports missing or ambiguous columns, returns no executable mapping when dirty, then uses explicit CSV decoding, projection and export. [ZIP content reconciliation](../examples/zip-content-reconciliation/README.md) hashes supported logical uncompressed members and finds a same-size/same-CRC change invisible to declared-metadata comparison. | Normalized typed input and bounded local saved bytes only; no identity/provenance inference. ZIP manifest does not verify whole-file byte identity, all local header metadata or safe extraction by other readers; never extracts or runs content. |
| Procedural memory and editor handoff | [Runtime procedural replay](../examples/runtime-procedural-replay/README.md) distinguishes successful business outcomes from calls that merely returned; only reviewed supported trace families feed a source-bound freeze. [Reference draft Workspace command](trace-motifs.md#open-a-verified-source-bound-draft-in-studio) admits separately pinned artifact, plan, fresh cases and sample; fresh pure verification must pass before sample type-check and editable Workspace output. Independent tests refuse schema 1, stale pins, reused source inputs and wrong fresh oracles; sample is never executed implicitly. | Declared trace identities and hashes are not authenticated source provenance; no automatic skill installation, unreviewed dispatch, model training or universal correctness. A reviewer must explicitly choose pins and promotion policy. |
| Bounded foreground service, AL05–AL06 | [One dedicated local WATCH–Worker service](../examples/watch-worker-service/) binds the existing pure schedule and exact Worker route to an immutable absolute target, counts failed slots separately, journals admissions in the same Store transaction and only claims the exact pinned outstanding job. [Pinned fence and dedicated refusal tests](../workerqueue/service_test.go) and [process-exit journal tests](../jobs/worker_service_process_unix_test.go) cover unrelated expired leases, stale completion, and before/after commit. The actual Linux stock CLI checker observes a running claim, kills only its owned process group, waits through persisted lease expiry, resumes attempt two, and obtains two exact signed MaxInt64 results; cancellation and terminal replay are separately verified. | Foreground, bounded retained jobs, no pruning or automatic restart, no remote Worker, native Windows, external action, persistent deployed scheduler or exactly-once external effects. The 5,000-atom goal is separate and remains open. |
| Python boundary | Sync and async [queued WATCH SDK](../python/README.md#explicit-same-store-watch-to-worker-admission) use trusted stock CLI once per explicit request; [reference draft SDK tests](../python/tests/test_reference_draft_workspace_sdk.py) verify native fresh gating and closed Workspace output. The native CLI enforces plan and artifact pins; SDK validates bounded responses, does not duplicate the oracle, auto-run Worker, save/publish the Workspace or retry automatically. The 517 native CLI passed focused Python tests including queued receipt replay, exact state bounds and canceled/invalid transport. | No assertion that a downstream private application uses these APIs. The separate real host, live permissions, skills, goals, models and lifecycle must be validated on its exact pinned deployment. |

## Product gates still open

| Original requirement | Local evidence | Acceptance still needed |
|---|---|---|
| AL09: Python can continue a durable execution | The [protocol 1 pure profile](protocol.md) stays unchanged. The new [opt-in pure prefix profile](pure-prefix-wire.md) and installed async SDK prove checked resume across separate subprocesses. An [original domain formula](../examples/assistant-prefix-restart/) also recovers through a fresh Python host after a deliberately discarded committed response. A separate [opt-in stock CLI witness](../examples/worker-commit-reply-crash/) observes a committed local result before killing its owned coordinator with the reply pipe full; a fresh process reads the same result and retry processes zero jobs. The [SQLite index Workspace](../examples/sqlite-index-audit/) also matches the exact installed Python task-checkpoint flow. A separate [stock pure checkpoint witness](../examples/checkpoint-task-commit-reply-crash/) verifies an observed commit survives termination of its own CLI process before a stdout reply. | External action/approval handoff, downstream host identity and real application lifecycle remain separate gates. The explicit queued-WATCH SDK proves only same-store admission, not remote execution or completion. |
| AL09–AL11: the actual downstream assistant uses the runtime | [Public integration examples and the installed client](sdk-smoke.md) prove the boundary with isolated fixtures. Studio exposes a visual formula editor and actual completion evidence. A two-branch editable Workspace (historical Workspace not included in this public snapshot; related [parallel step-detail tests](../studio/preview_parallel_step_test.go)) shows only the exact arguments and result of the selected atom after an explicit run; passive navigation does not execute the formula. This is a single-worker diagnostic, not a parallel timing test. A [public local fallback fixture](../examples/python-assistant-fallback/) compares real legacy output with the pinned native calculation before deployment: only explicit disablement or confirmed pre-dispatch binary absence permits the separately authorized route. | Verify the downstream Python task, skill, trigger, goal, knowledge, model/MCP and UI paths on the same pinned revision with authorized isolated fixtures; show normal fallback when explicitly disabled or the binary is confirmed absent before dispatch. A public mock or an in-process ASGI demo is not deployment or a verified private integration. A [public trigger-to-skill example](../examples/python-trigger-skill/) verifies in the installed Python SDK that a committed local event admits one reviewed pure job, changed plans are refused before local publication, and identical redelivery reuses the queued job without dispatching another. |
| AL10: expose a typed formula as a callable method | The [same-listing comparison](../examples/kirov-same-listing-photo-api/) has one locked local JSON method and matching OpenAPI contract. One synthetic request compares the price and image bytes across two saved captures. The native CLI and real loopback HTTP are checked by the full gate; a separate test with the current installed SDK matched the exact result in sync and async calls. | No remote deployment, account access or live listing collection is verified. The method does not establish capture dates, current availability or a sale. |
| AL10: MCP integration | [One explicitly selected pure locked tool over bounded MCP stdio](../examples/locked-mcp-tool/) is exercised by an independent subprocess client on macOS and in isolated Linux arm64 userspace, with exact typed results and stale startup pins refused. A separate [editable Studio workspace parity check](../examples/locked-mcp-studio/) uses that exact same compiled plan and result. The [installed official TypeScript SDK check](../examples/locked-mcp-official-client/) verifies the real one-tool stdio path and exact int64 via lossless text parsing; the ordinary JavaScript structured Number rounds it. A [separate string-wire fixture](../examples/locked-mcp-decimal-client/) preserves both signed limits in ordinary structured content without changing the numeric tool. The [fixed two-tool profile](../examples/locked-mcp-pair/) admits both locked pure routes before any reply; an independent installed official client also checked stable naming, hidden unselected routes, and atomic refusal of a changed second pin. | Downstream assistant integration, broader clients, approvals and authenticated connectors remain unverified. No network transport or full MCP conformance claim. |
| AL05–AL06: restart-safe trigger and verification lifecycle | [One-shot observation event](../examples/observation-event-audit/), durable CLI, independent local claiming, [stock Worker retry exhaustion](../examples/queued-archive-retry/), [pre-dispatch local event cancellation](event-wait.md), [exact local queue cancellation](worker.md#cancel-a-queued-job-by-exact-identity) and provider simulator acceptance cover distinct failure modes. The [explicit operator event-to-Worker bridge](../examples/event-to-worker-audit/) reads a committed pure event result, checks its exact task binding, deliberately discards a committed local submission reply and recovers the matching job in a new process. A different task under the same job ID and plan is refused. The scripted run verifies one committed aggregate after concurrent coordinators and repeated deliveries on macOS and in Linux arm64 userspace. The separate Go integration test now combines these fixture formulas: it stops an owned worker process after pure computation but before commit, then verifies lease-bound recovery and one exact durable result. | This test does not crash the stock CLI deployment, prove atomicity between the two stores, or prove exactly-once external effects. The newer scheduled route proves a distinct one-store pure admission/recovery profile, not an atomic event-to-queue transaction. [A read-only local projection](../examples/committed-worker-report/) exposes just a reviewed typed field of a matched committed Worker result without re-running it. Recovery of real confirmed effects, hosted triggers and third-party integration remain open. |
| AL07–AL08: broad catalogue, portable workflows and independent evaluation | Six original scenario families have examples. Installed and browser checks establish many real pure operations; the verified 539-operation checkpoint does not reach the 5,000-atom target. Existing [paired review](draft-review.md) separates reviewed cases from fresh holdout. A [historical archive impact audit](../examples/historical-archive-impact/) compares selected evidence across two supplied snapshots at fixed decision cutoffs; a deterministic synthetic oracle checks publication boundaries and provenance-only changes. It does not attest actual source availability. An [independent LibreOffice capture and separate CSV](../examples/xlsx-csv-reconcile/check-independent.py) (historical input corpus supplied separately, not included with this checker) matched the frozen synthetic inventory oracle from Studio, native text and portable CLI, installed Python SDK, and a disposable Worker. No real inventory system was read or changed. | Add distinct, audited domain operations with typed contracts and runnable cases; independently authored unseen tasks and separate local capture acceptance. Report live provider coverage separately from parser, fixture and simulator results. |
| AL12: exact release candidate verified across supported environments | The [release checklist](implementation-checklist.md#local-build-evidence) distinguishes local execution, cross-compilation, container execution and unsigned packaging. | Re-run the release matrix on an explicitly accepted candidate. Strict JSON and both flat and bundle text DSL round trips have bounded fuzz passes. The current source and Python SDK carry Apache-2.0 license text; recheck dependencies and notice/redistribution requirements on the release source. Native Windows queue/store/SDK execution, a real separate-device Worker, minimum versions, signing, distribution and private deployment require separate acceptance. |

A [fresh Python application result reader](../examples/asgi-checkpoint-result/)
uses the installed async SDK to show a reviewed change count only after an
operator finishes a recovered public checkpoint. Wrong pins disclose no
result, and repeated reads leave the store unchanged. The example does not
open a listener or verify the downstream private deployment.

The [acknowledgement and verification test](verified-action-lifecycle.md)
uses an in-memory provider and a separate synthetic read. A confirmed
write alone does not expose a report; an unknown result stops before the
read. The fixture never performs an external action.

The [two-revision Worker replay](../examples/two-revision-worker-replay/)
uses independently pinned synthetic inputs, one plan and two exact tasks. Its
comparison separates changes at a declared publication boundary from unchanged
pre-publication decisions and identifies provenance-only drift. Each read is
checked separately; this is not a cross-store transaction or live-source audit.

The [locked three-CSV route](../examples/three-csv-local-api/)
exports the existing formula as one typed local API and verifies the
manifest, lock and contract against independent merge and conflict cases.
Request admission checks structure; execution still checks CSV headers
and row constraints. The optional loopback check verifies actual HTTP and
stops the temporary listener.

The [named formula reuse example](../examples/named-reuse-workspaces/)
proves the same reviewed calculation and typed contract can be embedded in
two independently authored Workspaces. Both run in fresh CLI processes after
the temporary source packs are removed. This checks offline portability,
not browser editing or package publication.

The acceptance tables are intentionally evidence-based: a successful local
run, a passing fixture and a verified operator deployment are different
claims.
