# Guarded HTTP actions in a Go host

Use [RunHTTPAction](../webdata/run_http_action.go) for a reviewed formula
that reads a resource, conditionally submits a JSON object and reads it again.
The host owns the permissions, stable operation ID and persistent journal.

```go
registry := std.Registry()
if err := webdata.Register(registry); err != nil {
    return err
}
result, err := webdata.RunHTTPAction(ctx, registry, source, inputs, webdata.HTTPActionOptions{
    Gets: []webdata.HTTPGet{
        {Step: "before", URL: stateURL},
        {Step: "after", URL: stateURL},
    },
    Post: webdata.HTTPPost{Step: "commit", URL: submitURL, Body: al.Inputs{"next": "done"}},
    PlanHash: reviewedPlanHash, Operation: stableID, Store: durableStore,
})
if err != nil {
    return err
}
verified, _ := result.Outputs["verified"].(bool)
```

Supply a fresh registry on each call. To compile a plan for review, register
`webdata.NewReader(nil).Atom()` and a non-executing `al.Func` with
`Descriptor: webdata.PostJSONIfSpec()` in a separate registry. Compile with
`al.Read` and `al.External` allowed. Review the actual decision and the
verification predicate before pinning the plan hash. The structural check
requires a path of data references from the last GET to the Boolean output
`verified`. It cannot establish the meaning of a predicate.

## Execution and recovery

* The manifest names 1–7 preliminary GETs followed by one final GET. All
  requests share the exact HTTPS authority. Each preliminary read must be
  a dependency of the POST. The final GET must be an unconditional call
  that depends on the POST. The host checks resolved URLs and the exact JSON
  object at dispatch, even when `enabled` is false.
* Live execution requires a durable transactional `al.Store`. Keep it
  across restarts. An in-memory store is suitable only for tests. Choose a
  stable 1–128 character operation ID using letters, digits or `._:-`.
  Before any request, the store binds the operation to the source bytes,
  plan, inputs, permissions and normalized body. The guard records an
  intent before transmission. Reusing the ID with changed settings fails
  with a conflict. Reusing the original settings only repeats the reads.
  Even an interruption before submission consumes that ID. Replacing
  the store or changing the ID loses this protection.
* `Delivery` records `skipped` for a disabled first attempt, `attempted`
  for any received HTTP response and `unknown` for an uncertain delivery.
  A recheck returns the stored label when available. Only the latest
  post-check determines `verified`. A false value can accompany a nil
  Go error. An error can occur after a submission. Recheck with the same ID.
* For offline replay omit the store and bearer. Supply ordered
  `Replay: []webdata.HTTPReply{{Step: "before", Body: "pending"}, {Step: "after", Body: "done"}}`.
  Replay uses an isolated temporary journal and no network. An enabled
  POST returns `simulated`. A supplied plan pin still has to match.
* Keep credentials in the optional live-only `Bearer` field. Trust the
  endpoint and protect returned data. No redirect is followed. The POST
  response body never enters the formula.

The [tests](../webdata/run_http_action_test.go) demonstrate a dropped
response, a lost receipt transaction, a changed precondition and a server
that accepts a submission without changing the observed state.
