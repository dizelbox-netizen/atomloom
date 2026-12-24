# Explicit local event-to-Worker CLI

This profile wraps the separately verified pure `process.EventWorkerRoute`
API. It never starts a listener, event provider, background Worker or queue
drain. A trusted local operator supplies events and independently retains
pins. Event-envelope source is a label, not an authentication credential.
The existing event-wait and queue commands retain their previous behavior.

## Review exact documents once

Compile editable text to JSON deliberately, for example:
```sh
atomloom compile-text event.loom > event-plan.json
atomloom compile-text worker.loom > worker-plan.json
atomloom validate event-plan.json
atomloom validate worker-plan.json
```
Retain the two semantic hashes from validate and the exact SHA-256 of each
JSON document. Create the closed route-spec JSON with seven required keys:

```json
{
  "schema": 1,
  "event_sha256": "<exact event JSON SHA-256>",
  "event_plan_sha256": "<event semantic plan hash>",
  "worker_sha256": "<exact Worker JSON SHA-256>",
  "worker_plan_sha256": "<Worker semantic plan hash>",
  "attempts": 2,
  "queue_profile": "local-v1"
}
```

The fixed reviewed queue profile uses local-a/local-b, 20-second lease and
1-second retry delay; attempts 1–16 are explicit. Save this spec's raw SHA.
Every command requires the same four option/value pairs below (order
independent; duplicates, extra keys and omitted fields refuse):

```sh
atomloom event-worker-review --event-document event-plan.json --worker-document worker-plan.json --route-spec route.json --expect-route-spec <spec-sha>
```

Review reads exact local files (regular, bounded, final-component no-follow
on supported Unix), validates raw hashes and recompiles pinned pure plans
without execution or owner-store access. It returns schema 1, both byte and
semantic pins, reviewed queue profile/attempts and the route binding. Save the
binding independently. Spec max16KiB; each document max256KiB; output max1MiB.
The binding covers the canonical portable plans and queue profile/attempt
policy, not physical store identity or raw lexical formatting history.
Exact raw pins still apply on each invocation. Use an owner-private, explicitly
chosen local store path; do not treat a copied store as an independent identity.

## Explicit lifecycle

Below, COMMON stands for all four reviewed pairs above, and ROUTE stands
for `--store /owner/private/new-state --id chosen-id --expect-binding <binding>`.
Replace placeholders manually, do not pass literal angle brackets.

- `event-worker-arm COMMON ROUTE --source urn:example:synthetic-review --type example.review.v1 --not-before <time> --deadline <time>` creates only the route. It is the only action that may initialize an absent owner-private store. Local wall clock governs deadline; RFC3339Nano time with explicit offset normalizes UTC.
- `event-worker-signal COMMON ROUTE --revision 1 --event event.json --expect-event-file <raw-event-sha>` verifies exact raw event bytes and accepts once if in [not-before,deadline), event timestamp is not in the future and typed inputs match. Revision is canonical positive decimal. Raw SHA differs from the accepted canonical event digest returned in the receipt; use the latter for advance. Exact signal replay is read-only, even after admission/cancel. No queue or formula execution here.
- `event-worker-status COMMON ROUTE` reads the existing snapshot without initializing or acquiring a write lock. This is a historical route status, not a live job-completion claim. Accepted event payload is deliberately omitted.
- `event-worker-advance COMMON ROUTE --revision 2 --expect-event <accepted-event-digest>` executes only the reviewed pure event plan and atomically commits its result plus one historical Worker admission. Repeating the same digest after admission returns changed=false without re-executing or writing. It does not start Worker execution. A previously accepted event can be advanced after deadline.
- `event-worker-cancel COMMON ROUTE --revision <current-revision>` cancels before admission only; does not cancel a Worker. Cancel is not a replay command; inspect status after an ambiguous reply.

The versioned schema-1 JSON includes operation and route record with status,
revision, binding, plan pins, source/type and time window; event ID and
accepted digest appear after acceptance. Only admitted records expose typed
Worker inputs and admission (job ID, exact task and plan hashes). Mutating
route receipts include changed; raw accepted envelope, internal atom error
details and lease credentials are not returned.

Only after admission, explicitly run that exact task:

```sh
atomloom event-worker-run COMMON ROUTE --revision 3 --job <admitted-job> --expect-worker-plan <admitted-plan> --expect-task <admitted-task> --node local-a
atomloom queue-result-pinned --dir /owner/private/new-state --job <admitted-job> --expect-plan <admitted-plan> --expect-task <admitted-task>
```

The run action matches the admitted record/revision/identity and uses only
ClaimPinned, never a queue-wide claim; one pure child execution and matching
completion under existing Worker limits. It does not start another job. If
there is no claim, the response states claimed=false and reports the current
pinned status/attempt (which may be queued, running, retrying or terminal).
Only claimed=true plus a succeeded Worker receipt indicates a completed
invocation; the separately pinned result command returns validated outputs.
Targeted expired-lease settlement can change that task even without a claim.

A failed command or lost output is not evidence of rollback. Persistence
can report failure after publishing. Recover by reading the exact original
route/store with identical pins. Signal/advance can replay the identical
accepted identity; run recovery observes the exact pinned Worker status and
result. A pure evaluation can be repeated after lease expiry or precommit
failure; no exactly-once computation or external effects guarantee.

## Synthetic acceptance

The editable `examples/event-worker-atomic` formulas select fictional records
(including signed int64 extrema) and count the two lists. Run the independent
reference `check.py` or the separate-process native integration
`python3 check-cli.py /path/to/atomloom <exact-binary-sha256>` from that directory.
The integration creates a fresh temporary owner-private store, uses actual
local wall clock and performs only explicit synthetic commands. Expected
Worker output is review_count=2, unknown_count=1. It asserts route replay
bytes unchanged, no queue before admission, separately claims the exact
job, compares the unrelated job record intact, and cancels a second route.
