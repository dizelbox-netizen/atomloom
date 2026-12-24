# Durable scheduled formulas

`atomloom watch` runs a formula without a web server or incoming request.
Use a private local state directory. On macOS, Linux and FreeBSD it uses the
same checksummed, atomically written file store as the Go host.

```sh
state="$(mktemp -d)"
go run ./cmd/atomloom watch examples/scheduled-counter/flow.loom.json \
  --state-dir "$state" --every 2s \
  --initial examples/scheduled-counter/initial.json \
  --config examples/scheduled-counter/config.json
```

Stop with Ctrl+C. Restart using the **same** directory and arguments. The
counter resumes at the persisted value. To run at most one slot, add
`--once`; if it is not due, the JSON response says `"ran":false`.
To inspect the committed checkpoint after stopping the process, use
`--status` instead. In continuous mode stdout emits a JSON record after
each durable commit; it is not a durable delivery queue. `--pack FILE`
can be repeated in dependency order. The formula can be ordinary JSON,
.loom source, or an exported pure JSON bundle. The
[nested counter](../examples/scheduled-counter/bundle.loom) can start in
text and reopen from compiled JSON in the same directory; equivalent
representations use the same plan identity. Editing a nested definition
requires a new schedule or an explicit migration.

For a reviewed plan, read `plan_hash` from `atomloom contract-text FILE`
(or `atomloom contract FILE` for JSON) and pass it as
`--expect-plan HASH`. Watch rejects a mismatch before reading bindings
or opening the state store. The flag does not replace checkpoint
compatibility checks; those also bind settings and initial values.


## Inspect a committed schedule without taking its writer lock

With the same schedule formula, original interval and bindings, pass
`--inspect --as-of UNIX_SECONDS --expect-plan PLAN_SHA256` instead of
`--status` or `--once`. This is a metadata-only read of the current
committed snapshot. It uses the explicit UTC Unix second supplied by the
caller; it neither reads the current time nor starts a slot.

The response contains attempt, success and failure counts, last committed
slot, next due time, the latest eligible slot (or null), and how many
earlier due slots the existing skip policy would coalesce. It does not
return the persisted state, configuration, result, binding or failure
details. Missing, incompatible or corrupt state is refused without
initializing it. On supported Unix hosts a running writer may keep its
lock; the read sees one committed snapshot. In particular this is not a
historical snapshot lookup, a liveness check or a promise that the slot
will execute.

## Read-only web view

Add `--addr 127.0.0.1:7070` for a private local panel at `/` and JSON at
`/api/status`. The server and timer share one process and one store. Each
request reads the latest durable result. The panel offers a refresh link,
not a control endpoint; it displays output but not job state or config.
Finish the process with Ctrl+C to stop both.

## Contract and failure behaviour

A scheduled formula declares four inputs: `state: object`, `config: object`,
`tick: int64` (one-based attempted slot count) and
`scheduled_at: int64` (Unix seconds). It must return `state: object` and
may return `result`. The interval is a whole number of seconds, at least
one second and at most 30 days.

- The first slot starts immediately. If the process missed several slots,
  one latest due slot runs; the scheduler does not flood the queue with
  missed work. A clock moving backwards does not repeat earlier slots.
- State, last successful result, counters, and the next deadline commit
  together. A failing slot records the error code and preserves the last
  good state. A process loss before the commit can repeat the pure
  computation, but commits only once. After the commit, restart never
  executes that slot again. The Unix test interrupts a subprocess
  immediately after the real file store commits and verifies reuse of the
  checkpoint plus one new execution at the next deadline.
- Configuration, initial state, interval and plan hash are bound to the
  stored checkpoint. Changing them rejects the old checkpoint. Use a new
  private directory or write an explicit migration in a trusted host.
- Each tick has a three-second execution budget, bounded output and no
  network, command or other external effect. A trusted Go `jobs.Runner`
  can use another transactional store. To schedule real external writes,
  use the separately authorized provider ledger and reconciliation
  interface; this command does not grant it.
- The filesystem lock allows a single process per state directory.
  `--status` cannot take the lock from a running job. Do not put secrets in
  a job snapshot. Start the process yourself or under your own supervisor.

## Explicit Python SDK calls

The synchronous `Engine` and `AsyncEngine` expose `watch_status`
and `watch_tick` for trusted local formula and state paths. Both require
`every_seconds` and the reviewed `expect_plan`, and accept the original
`initial` and `config` paths where needed. Status never runs a slot;
tick attempts at most one due slot and returns an explicit `ran` flag
with the persisted record. Neither method starts a background process.
The wrapper passes through the existing platform and pure-plan checks.

Both SDK variants also expose `watch_inspect(store, formula, every_seconds=...,
expect_plan=..., as_of_unix=..., initial=..., config=...)`. Async callers
use `await`. This requires a CLI that supports the opt-in mode, returns an
immutable `WatchScheduleProjection`, and never starts the formula or opens
the scheduler's writer. When applicable, supply the original initial and
configuration files so the binding can be validated.

### Preview interval slots offline

```sh
atomloom inspect-interval 100 140 10 --policy catch_up --limit 2
# {"due":[100,110],"skipped":0,"next_due":120,"remaining":3}
atomloom inspect-interval 100 140 10 --policy skip --limit 2
# {"due":[140],"skipped":4,"next_due":150,"remaining":0}
```

Arguments are next due, as of (inclusive), and positive period in the same
caller-selected tick unit. All numbers are exact signed decimal integers.
The limit is 1–4096; catch-up returns the bounded earliest slots and skip
returns only the latest. Overflow fails without a report. This is a
calculation, not live scheduler or worker status: it reads no clock, file,
or queue and schedules nothing.

## Read one committed result

To retrieve the latest successful committed occurrence without running the formula
again, use the same formula, period and initial/config bindings, and pin the exact
plan, slot and tick. Obtain the expected slot and tick from a trusted record such
as the preceding metadata-only `--inspect` response. A slot advance between
those reads is a conflict, not a reason to use another result.

```sh
atomloom watch flow.loom --state-dir ./private-watch --every 30m \
  --expect-plan "$PLAN_SHA" --result --expect-slot "$SLOT" --expect-tick "$TICK"
```

The receipt is exactly `{slot, tick, result}`, with signed integer identities
and the formula's configured `result` output. An explicitly declared and
successfully returned JSON null remains null. A failed current slot does not
expose an older retained value. This is not a history API or delivery
acknowledgment; it reads one committed snapshot, takes no writer lock, and
does not create, modify, or advance the schedule.

Both Python SDKs expose `watch_result(store, formula, every_seconds=...,
expect_plan=..., expect_slot=..., expect_tick=..., initial=..., config=...)`.
The returned `WatchResult` holds the result as immutable data; it is omitted
from the receipt's Python representation. See the [native Unix SDK test](../python/tests/test_watch_result.py), including a read while the owned writer lock is held. The [isolated CLI checker](../examples/watch-result/check.py) is retained but relies on a scheduled-counter/flow.loom.json fixture not present in this checkout.

## Inspect the latest outcome without results

`--inspect-report --as-of UTC` reads the same committed snapshot as
`--inspect`, with the same plan, initial/config bindings and period. It emits
schema 1 with the evaluation time, schedule counters/slots and the last
outcome. It omits the state, job identity, paths, result and error details.
The supplied time changes only the calculation of eligibility: it does not
select a historic snapshot. A successful outcome does not establish that the
formula declared a result. The new mode does not run a slot, write the store
or acquire its writer lock; the legacy `--inspect` and `--result` remain unchanged.

Save the compact CLI JSON to a file you control. In local Studio, open
**Редактор блоков и дополнительные инструменты → Открыть отчёт о слотах
Watch**, select the file and explicitly open it. The browser does not upload
or execute it. An optional expected SHA-256 compares bytes only, not origin
or freshness.

## Commit one scheduled slot and a Worker admission together

Choose a new private state directory and two reviewed pure formulas. The schedule
continues to require state, config, tick, scheduled_at and object state output;
its result must also be an object with the exact Worker input ports. The Worker
file is a standalone compiled JSON formula or a portable JSON bundle (use
`compile-text` for editable text). Pin both reviewed plan hashes.

```sh
atomloom watch schedule.loom --state-dir ./private --every 30m --once \
  --initial initial.json --expect-plan SCHEDULE_PLAN_SHA \
  --enqueue-worker worker.json --expect-worker-plan WORKER_PLAN_SHA --worker-attempts 2
```

This opt-in profile is one-slot only, with no packs, background listener, external
effect or broad approval. It has a distinct schedule binding: changing period,
configuration, initial state, Worker canonical document/plan, attempt count or
queue configuration cannot attach to a previous checkpoint. The stock local
queue uses the same state directory and existing queue commands. Its receipt
contains job, plan_sha256 and task_sha256; a successful receipt is admission,
not execution or completion. No result is dispatched from a failed schedule slot.

A successful slot and its exact Worker admission (including queue initialization if
needed) commit in one Store.Update. Invalid Worker inputs, full queue, conflicting
job or queue configuration abort both mutations and do not advance the schedule.
A later retry keeps the usual missed-slot coalescing policy. The scheduler can
compute pure work again before a durable commit; a committed slot will not be
admitted twice after a lost reply. Subsequent slots use distinct deterministic IDs.
Existing ordinary watch and queue commands retain their normal contracts. The routed profile also refuses
structurally inconsistent queue membership, stored task seals and malformed
records before admission. These checks assume the trusted owner and private
Store; a checksum is not authentication or a defense against a writer who can
forge a completely consistent snapshot. An admission receipt is not current
queue status; terminal job pruning may retire its ID. The schedule retains only
the current slot receipt, not a historical delivery service. The local queue
retains its jobs and results according to the existing retention policy.

Run the Worker explicitly with `queue-run --dir ./private --node local-a --limit 1`.
Read its durable output with `queue-result-pinned` using the three admission pins.
This checks identity and result shape, not independent computational truth; compare
with an independent oracle when needed. See the offline [acceptance example](../examples/scheduled-worker-atomic/README.md).

## Bounded foreground scheduled Worker service

On macOS, Linux and FreeBSD, the separate `watch-worker-service` command
owns **one** exclusive, owner-private Store and executes a reviewed pure
schedule and its reviewed pure Worker in the fixed stock child process.
The directory must be absent, empty and owner-private, or an existing
dedicated service Store with precisely the same route and binding. Do not
reuse a general queue or another schedule's Store.

```sh
atomloom watch-worker-service schedule.loom --state-dir ./private-service \
  --every 2s --initial initial.json --config config.json \
  --expect-plan "$SCHEDULE_SHA" --enqueue-worker worker.loom.json \
  --expect-worker-plan "$WORKER_SHA" --worker-attempts 2 \
  --node local-a --max-slots 2
```

The Worker document is canonical JSON (standalone or portable bundle), not
text; compile it beforehand. Both plan pins are checked before opening the Store. The route's compiled
identity, interval, initial/config values, Worker document, attempts,
queue configuration, node and absolute target are bound. A changed value
or target refuses without advancing an existing Store. Target 1–32 counts
**all attempted slots**, including failed schedule formulas; it is not an
additional count on restart. Only successful slots admit jobs. The marker
and admission journal bind every worker job/plan/task pin to its slot; the
journal append, scheduled checkpoint and Worker admission are one Store
transaction. Unknown state, unrelated queue records, retired IDs, missing
pins or inconsistent counters refuse; nothing in that queue is consumed.
Historical jobs/results remain retained, never automatically pruned.

At most one owned job remains outstanding. On restart the service
reconciles that exact job and waits for its existing lease or retry due
time before claiming; it never claims another queue job. Only terminal
completion permits a new slot. The usual skip/coalescing policy applies
to delays. Retry budget and fixed child deadline are unchanged. A terminal
rejection or cancellation counts explicitly and the next slot can run;
a schedule failure increments its own counter without admitting a Worker.
An infrastructure error or queue limit stops without inventing a result.
The command waits with bounded polling, does not open a listener, and
writes only a compact terminal JSON report once the absolute target and
its final owned job are settled. On cancellation it exits without a
success report; a committed claim remains recoverable after lease expiry.
Restart manually with identical arguments; a finished run returns the
same report without another slot or job. No daemon, automatic restart,
remote worker, background deployment, external action or exactly-once
external effect is claimed. A pure computation can repeat after an
interrupted lease; only its fenced durable result commits.

### Observe a committed service snapshot without its writer lock

After preparing an exact service package, an owner can read:

```sh
atomloom watch-worker-service-status atomloom-worker-service.json \
  --expect-package PACKAGE_SHA --state-dir ./private-service
```

The exact package bytes and pure plans/configuration are revalidated
before accessing the explicit owner-private directory. This reads one
committed checksummed snapshot without the writer lock; a snapshot may
be visible before the writer acknowledges directory synchronization. It does not
initialize, repair, claim, advance, recover, cancel or execute anything.
Missing, corrupt, foreign or incompatible service bindings refuse with
no partial report. A marker without a slot gives zero observations; a
missing marker is not adopted.

Schema 1 reports observation `committed_store_snapshot`, the checked
package SHA, exact Store revision as decimal text, absolute target and
schedule counters, and the journal's owned jobs in one-based admission
order. For each exact job/plan/task identity it reports status, attempt,
stored lease/retry deadline kind and UTC deadline (or null), and a
successful result receipt with byte length and SHA-256 of canonical JSON,
verified against the reported pinned Worker output types. Inputs, result
bodies, state, configuration, lease tokens and paths are excluded. The
output is bounded to 64 KiB. Retrieve a particular result separately with
the existing `queue-result-pinned` command and exact three pins.

`target_settled` means the target is reached and no owned job remains
pending; it does not mean all work succeeded. Running denotes stored
status, not process liveness or current lease validity. No wall-clock
interpretation, historical lookup or automatic control is performed.
The package SHA identifies this read's checked artifact; persistent
binding is the exact execution route/settings, not original Workspace
file provenance. See the [owned native checker](../examples/watch-worker-service-status/).

Studio Compose → «Посмотреть сохранённый снимок расписания + Worker»
opens the separately selected package and status JSON **only in the current
tab**, after the owner supplies independently obtained SHA-256 pins for both
files and clicks the open button. It verifies those bytes, the closed status
schema, the package/worker-plan/target/attempt/interval binding, the job pin
spellings and admission order, status-specific deadlines and receipts, and
counter consistency. Integer tokens are checked losslessly; the store
revision is preserved as exact decimal text. Package contents, input values
and result bodies are not displayed. The viewer does not recompile the
package, rederive private job/task identities, read the Store, verify result
contents, authenticate provenance, infer freshness, or infer running-process
health from a saved status. It makes no request, starts no task and does not
poll; changing either selection or pin immediately clears the old view.

