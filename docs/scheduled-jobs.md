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
from the receipt's Python representation. See the [isolated CLI
acceptance example](../examples/watch-result/README.md).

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
