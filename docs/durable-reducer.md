# Opt-in durable request reducer

A formula can maintain application state without a network or external effects.
The first embedding profile in `apphost` runs a trusted, capability-free pure plan
when its caller explicitly submits a JSON request. This is separate from the
stateless `Application` routes, scheduled `watch` and one-shot event waits.

## Contract

The reviewed plan has precisely two input ports, `state: object` and
`request: object`, and two output ports, `state: object` and `result` with a
declared JSON kind. No other input, output or side-effect permission is inferred.
Use the complete compiled plan hash and the SHA-256 of the exact initial JSON
object bytes, together with a fixed receipt count limit (1–32), in
`DurableReducerSpec`. Use a **dedicated**, trusted `atomloom.Store`.
`OpenDurableReducer(ctx, store, plan, spec, initial)` checks this binding and
the prior record without initializing it or running the plan. The Store must
be empty at revision zero or contain exactly this reducer's committed journal.
A changed plan, initial pin, receipt cap, foreign record or corrupt shape
refuses without running. A new binding needs a new private Store.

Call `Apply(ctx, requestID, rawJSON)` explicitly. IDs are 1–64 ASCII letters,
digits, underscores, dots or hyphens, beginning with a letter or digit; they
are caller-assigned identifiers, not credentials. Requests must be one JSON
object, with the normal AtomLoom exact signed-int64, duplicate-key and
structural checks. The implementation fingerprints **the exact original
bytes**, not a normalized object: whitespace and property-order changes
are different requests. Invalid encoded requests are rejected before checking
deduplication. The request body and internal state are never included by
the reducer in the returned receipt; the formula author still controls
its explicit `result` and must not publish sensitive data there.

On success the Store commits the new state and canonical encoded receipt
together. A receipt contains only schema version, request ID, request-byte
SHA-256, pinned plan SHA-256, one-based ordinal and typed `result`:

```json
{"schema":1,"request_id":"order1","request_sha256":"<sha256>","plan_sha256":"<sha256>","ordinal":1,"result":2}
```

Repeating an accepted ID with the same exact bytes returns the identical
committed receipt; it does not execute the plan again or change the Store
revision. A different valid body under the accepted ID is a conflict. A
request that does not commit has claimed no ID and may be submitted again.
Receipt retention is deliberately bounded and non-pruning: an accepted ID
is never silently forgotten or made reusable. At the receipt-count cap new
IDs refuse; old exact receipts remain available. Request and state JSON are
each at most 256 KiB, an encoded receipt at most 256 KiB, and the whole
encoded journal at most 2 MiB. A proposed write exceeding the byte cap
fails without changing the record. The standard 10,000-step, 4 MiB execution
output budget and three-second plan timeout apply to computation; those are
cooperative engine bounds, not an end-to-end deadline or a system resource
sandbox. Store lock acquisition and storage I/O are not context-interruptible.

The plan executes inside the Store transaction. Registered handlers must be
trusted pure and must not reenter that Store. Concurrent callers serialize
with the Store's transaction; this profile adds no external authentication,
HTTP server, queue, timer, or worker by itself. A FileStore is owner-private,
with the existing exclusive process lock and atomic save. A process loss
before commit may repeat pure computation. A commit followed by a lost
response is recovered through the same ID and exact body. A failure or
cancellation observed at the final context check inside the Store update
callback aborts the update. Actual Store publication follows that callback:
cancellation after its last check can still commit, even before the storage
write finishes. A storage operation may also report an error after
publication. Neither case proves rollback; retry the same ID and exact
original body to recover a committed receipt. No exactly-once computation
or external-effect guarantee, or resistance to tampering by a process with
write access, is made. The plan
hash identifies a compiled plan, not its host handler implementation.

The repository's synthetic counter tests use exact signed-int64 results,
concurrent duplicate calls, request/receipt limits and process-restart
replay with no provider, remote network, or real-world action.
