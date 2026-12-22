# Local coordinator handoff

Two independent processes can run a `process.Host` against the same existing,
owner-private local directory on Darwin, Linux and FreeBSD. Each process opens
its own handle. One trusted operator provisions the directory once with
`atomloom.OpenFileStore` and closes that handle before starting either host.

```go
db, err := process.OpenCoordinatorStore(dir)
if err != nil {
    return err
}
host := process.Host{DB: db}
guard.Store = db
```

Each `View` and `Update` takes the existing exclusive file lock for one
transaction. The lock is released before fetching a page, evaluating a plan,
waiting on policy or calling a provider. Keep transaction callbacks short and
never reenter the store. A busy lock returns `Conflict` before the callback.
Reload the run and check its current status and revision before scheduling
another attempt. A missing store is never initialized by a coordinator.
Replacing the directory or its lock invalidates a previously opened handle.

A tick claims one revision and spends one attempt. Until its lease expires,
another coordinator cannot claim that revision. At expiry the old tick loses
the right to publish either success or failure, even if no replacement has
claimed it. A new claim changes the revision, so an old process with a slow
clock cannot overwrite its successor's result. A policy callback that spans a
pause or expiry cannot grant fresh authority. Writes and external actions also
recheck authority after an authorization notification.

## Reproduce the handoff

```sh
go test -race -count=3 -run '^(TestCoordinator.*|TestExpired.*)$' ./process
```

- In `TestCoordinatorReceiptHandoff`, one page is already complete. The first
  host confirms item A and stalls after a synthetic provider records item B,
  before the receipt reaches the host. The second host waits for lease expiry,
  reuses A, looks up B by the original key and commits the page once. The late
  host receives `Conflict`. The provider log contains one write per item.
- In `TestCoordinatorEventHandoff`, an exact redelivery while the old host
  is alive and another after completion leave the store revision unchanged.
  A changed payload under the same event ID is rejected. Only one result is
  committed, including an integer larger than the JavaScript safe range.
- The other tests cover lock contention, rollback, directory replacement,
  expiry before a successor arrives, and revocation during authorization.

## Operating limits

Use a local filesystem with working file locks and atomic rename, stable
owner-managed paths, and a shared trusted clock. A process stuck inside a
transaction can still hold its lock. The host supplies scheduling and bounds
retries. This adapter provides no cross-machine consensus or leader election.

A check cannot recall an in-flight request. Use the same trusted subject,
host, operation, plan and deterministic page source on every attempt. Providers
must honor idempotency keys and support receipt lookup. An uncertain outcome
requires reconciliation. The effect ledger may retain a confirmed receipt
even when a stale coordinator cannot commit its page.
