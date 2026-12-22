# Durable event-gated formulas

The Go host can wait for a typed event without keeping the formula or a
worker running. Use the local CLI or Go embedding API. Neither is a remote
endpoint or an extension to the pure stdin/stdout protocol.

1. Compile a **pure** formula against a trusted registry, open a private
   `atomloom.FileStore`, and arm it with
   `process.Host.StartEventWait(id, plan, source, type, notBefore, deadline, attempts)`.
   The host binds the compiled plan hash, source, type and arrival window.
2. Authenticate the producer in the host before calling `SignalEvent` with
   the current revision and a CloudEvents JSON envelope. Source and type
   are literal identifiers, not credentials or locations to fetch. Event and
   run IDs are 1–128 ASCII letters, digits, dots, underscores or hyphens.
   The event body is limited to 256 KiB. The formula's input port names
   and types must match the event's `data` object exactly.
3. Call `Tick(ctx, id, revision, plan, nil, limits)` for a queued run.
   For an event run the host reads only its accepted data; alternate input
   sources, caller checkpoints and effect execution aren't used. If the
   worker disappears with an uncommitted result, the next tick may
   recompute pure work after the durable lease expires. Revision fencing
   commits one result. A terminal run drops the staged input.
4. After restart, reopen the same private store and use `Get(id)` to resume
   with a fresh revision. A semantically identical accepted delivery is a
   no-op, including after completion: replay compares known CloudEvents
   fields, normalizes time and ignores extensions. Reusing the same event
   ID with altered content is a conflict. This one-shot behavior is scoped
   to the run, not a broker's global delivery guarantee.

Before arrival, `Tick` cannot run it. The deadline gates *arrival*, not
a result already queued before the deadline; the host may complete that
queued work after the deadline. A waiting run becomes rejected on an
expiry tick if no event was accepted. No background loop is started.

A durable store may contain sensitive input until completion. Keep the
directory private and do not expose raw `Run` records as API response
objects. The file checksum detects corruption, not tampering by a process
with write access. A process crash may require pure computation replay;
this is not an exactly-once claim for external actions.


## Local CLI

```text
atomloom event-arm FORMULA --store DIR --id ID --source SOURCE --type TYPE --not-before TIME --deadline TIME
atomloom event-signal FORMULA --store DIR --id ID --revision N --event FILE
atomloom event-tick FORMULA --store DIR --id ID --revision N
atomloom event-status --store DIR --id ID
atomloom event-result --store DIR --id ID
```

- Times are RFC 3339. Supply a private local store directory and use the same
  pure formula version for arming, submitting and ticking. Arming sets a
  three-attempt budget. The command doesn't start a server or background loop.
- A trusted pure formula can be ordinary JSON, a `loom bundle 1` source, or
  the corresponding portable JSON bundle. You can arm with text, then
  signal or tick using its compiled JSON. A change to any reachable nested
  definition is rejected as a different plan before changing the run.
- Use the current revision given by `event-status` or by the preceding
  command. A stale revision cannot advance a run. A valid exact replay is
  a no-op and returns `accepted: false`; changing its accepted content is
  a conflict.
- `event-signal` reads one bounded regular file containing a CloudEvents
  envelope and does not execute the formula. Run `event-tick` separately.
  The local operator is responsible for authenticating the event source
  before submitting an event; the source string is not credentials.
- Status, arm, signal and tick report identifiers and state, not event data
  or result values. `event-result` explicitly returns the one persisted
  result only after success. Keep its output private when it contains
  sensitive data.

The repository's subprocess acceptance test creates a private temporary
store and runs every operation in a separate process. It generates a
fresh timestamp for the synthetic `examples/event-wait-cli/event.template.json`,
checks replay and stale revisions, and reads back the exact maximum int64.
Its second scenario arms the [inventory bundle](../examples/event-wait-cli/bundle.loom),
switches to its compiled JSON in separate processes, and rejects a mutated
nested definition both before and after accepting the event.

```sh
go test ./cmd/atomloom -run '^TestEventWaitCLISubprocess$' -count=1
```

On a supported Unix host, status and result read an existing owner-private
snapshot even if the writer currently holds the store lock. These
commands do not create a directory, state file or lock, and cannot
advance a trigger. A visible snapshot is not a live lease or a guarantee
that the writer has already synced the directory. Signaling and ticking
require an existing store and the exclusive writer lock. Arming remains
the explicit initialization command.

### Inspect the current gate at an explicit time

```sh
atomloom event-status --store ./local-store --id sample-run --at 2026-12-19T14:00:00Z
```

With an explicit RFC3339Nano timestamp, the existing read-only status
includes a gate projection for the **current committed snapshot**:
`not_open` before the not-before time, `waiting` from that time up to
the deadline, `expired` at or after the deadline, or `matched` when an
event has already been accepted. An accepted event remains matched when
inspected beyond the original deadline, which governs arrival only.

The projection does not tick, signal or change the store; persisted
status and revision remain as recorded. It is not historical replay or
a prediction of admission. The original command without `--at` keeps
its existing output.

The installed Python SDK exposes read-only
`Engine.event_status(directory, id, at=timestamp)` and `Engine.event_result(directory, id)`.
The async client has the same methods. Passing an explicit timestamp
checks the projection at that instant, not historical state.
Neither method initializes, signals, ticks, or creates a lock.
Reading the result is separate from reading status and may return
sensitive output to the calling process. On unsupported hosts the
CLI reports that the local event store is unavailable.


The writable CLI commands accept an optional `--expect-plan HASH`;
a mismatched plan is rejected before the store is opened. The Python
methods `event_arm`, `event_signal`, and `event_tick` require this
pin. For an editable .loom file, use `engine.compile_text(source)["plan_hash"]`;
for portable JSON, use `engine.contract(document)["plan_hash"]`.
Signal supplies a local event file and the current revision; it does
not run the formula. Tick is a separate explicit call. The caller
authenticates the event producer before signaling. Neither the
sync nor async SDK starts a listener or schedules background work.

### Cancel a waiting or queued pure event

```text
atomloom event-cancel FORMULA --store EXISTING_DIR --id ID --revision N --expect-plan SHA256
```

This explicit local command needs the exact existing run and current
revision and a separately reviewed plan pin. It checks both the supplied
formula's purity and the plan already bound to the run. It never creates
a store. Only `waiting` and `queued` runs may change to `canceled`. The one
terminal commit advances the revision and drops any staged event input;
it does not run the formula. A canceled run cannot accept a new delivery,
tick, return a result or reopen. If it already accepted an event, exact
redelivery retains the normal read-only `accepted: false` response and
does not revive it; a changed redelivery is rejected.

This is a before-dispatch fence, not active worker cancellation,
resurrection, remote delivery, or proof that an external effect was undone.
A running or terminal run is refused. A racing tick or outdated revision
can produce a conflict, including while the existing store lock is in use;
inspect durable status again instead of retrying blindly. These commands
assume a trusted operator and a private store, not a privilege token
supplied by an event.

The native subprocess test also releases a tick and cancel at a common host
barrier on one synthetic queued revision. Either may win, but the losing
writer must report a conflict and a fresh process must confirm the winning
state. Cancellation leaves no result; a winning tick produces the exact
expected int64 result. The barrier does not establish simultaneous internal
execution or force a particular scheduling order.
