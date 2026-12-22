# Reuse HTTPS connections in a Go host

Create one `webdata.HTTPPool` for each trusted profile. Keep the pool in
the host process across runs. Each run still receives a fresh registry,
formula, input and exact request permissions. The pool shares only the
HTTPS transport.

```go
pool := webdata.NewHTTPPool(nil)
defer pool.Close()

// The host owns the manifest and supplies fresh inputs for every call.
read := func(ctx context.Context, source []byte, input al.Inputs,
    opts webdata.HTTPSequenceOptions) (webdata.HTTPResult, error) {
    registry := std.Registry()
    if err := webdata.Register(registry); err != nil {
        return webdata.HTTPResult{}, err
    }
    return pool.RunHTTPSequence(ctx, registry, source, input, opts)
}
```

For an action use `pool.RunHTTPAction(ctx, registry, source, input, opts)`
with the same [reviewed plan hash, operation ID and durable journal](http-action-go.md)
as the standalone runner. Keep the journal across restarts and pool changes.
A connection failure or cancellation can occur after a submission reaches
the server. Recheck with the **same operation ID**. A different ID authorizes
a new attempt.

## Check permission at dispatch

The host can recheck permission for each outgoing request. Capture the
current approval and expiry check in a callback. The step ID identifies the
entry in the host's reviewed manifest.

```go
ctx = webdata.WithHTTPAuthorization(ctx, func(ctx context.Context, step string) error {
    return permissions.Check(ctx, profileID, step)
})
ctx = webdata.WithHTTPOnStep(ctx, func(id string, completed, total int) {
    fmt.Printf("%d/%d %s\n", completed, total, id)
})
result, err := read(ctx, source, input, opts)
```

* Each authorization check must return `nil`. A missing function passed to
  `WithHTTPAuthorization` or an error denies dispatch. Nested checks all
  apply. The runner discards private error details. Omitting the hook leaves
  the standard manifest and guard checks in place.
* A live POST checks authorization after recording its durable intent and
  before handing the request to the HTTP client. A denial sends no POST.
  The journal still consumes the operation. A recheck can report `unknown`
  and read the current state. Skipped and previously attempted submissions
  require no outgoing POST check.
* The progress callback runs synchronously after each successful top-level
  step, including pure calculations and replay. A failed step emits no
  completion event. A completed conditional step may have skipped submission.
  Inspect `Delivery` and `Outputs["verified"]` for the outcome.
* Both hooks work with the standalone guarded runners as well. Keep
  callbacks short and avoid reentering the same pool from a callback.

## Rotate or revoke access

Changing the exact HTTPS authority or bearer discards the old transport
before the next run uses the new one. The pool keeps a credential digest
for comparison. A changed permission scope may retain the same token.
For that case, stop submitting work under the old scope and call
`pool.Invalidate()`. It cancels active and queued live runs, closes idle
connections and allows subsequent runs to create a new transport. The host
must stop issuing revoked credentials. Invalidation cannot recall a request
already sent.

`pool.Close()` is idempotent. It invalidates the pool and permanently rejects
new live runs. A non-nil `Replay` bypasses the pool and authorization hooks,
even after close. Replay uses the original offline validators and cannot
fall through to a live request.

## Connection and trust limits

* The pool serializes live runs. One run can hold the transport while up
  to 15 others wait. A full pool returns `al.Limit`. Use a context deadline
  to bound time in the queue and execution.
* One HTTP/1 connection can be active or idle. Idle connections expire after
  30 seconds. Each request has an eight-second client timeout. The transport
  disables redirects, proxies, cookies and automatic retransmission on a
  broken reused connection. A server can close a connection at any time.
* `NewHTTPPool(nil)` verifies HTTPS against system roots. For an isolated
  local test, create `roots := x509.NewCertPool()`, call
  `roots.AddCert(server.Certificate())` on a local `httptest.NewTLSServer`,
  then use `NewHTTPPool(roots)`. The constructor clones the trust pool.
  The URL determines the verified server name. No client, transport or
  TLS verification override is accepted. To replace trust roots, close
  the old pool and construct a new one.

The [TLS tests](../webdata/http_pool_test.go) cover reuse across independent
runs, credential and origin changes, wrong server names, revocation between
GET and POST, connection loss and concurrent cancellation.
