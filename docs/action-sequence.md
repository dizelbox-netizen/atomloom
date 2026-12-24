# Link verified actions across systems

A sequence is an ordered list of self-contained formulas. Each stage has its own inputs, effect profile and verification output. A later stage can consume an earlier result. Its permissions remain independent. For instance, a browser can verify an item, then a separate API can record the result.

Start with the [worked sequence](../examples/action-sequence/sequence.json) and its [saved reply fixture](../examples/action-sequence/replies.json). Its two documents can also run independently under the browser and HTTP action runners. The CLI and Python methods here support local planning and offline replay. Live execution requires a trusted Go host.

## Sequence and replies

The JSON envelope has exactly two fields. Set `schema` to 1 and `stages` to an ordered array of 1–16 stages. Each document and the complete replies file must fit the 4 MiB JSON limit. Use a strict JSON object for each formula. Duplicate keys, fractions, exponents and out-of-range integers are rejected.

| Field | Meaning |
| --- | --- |
| `id` | Unique stage identifier, starting with an ASCII letter and followed by at most 63 letters, digits, underscores or hyphens. |
| `profile` | `browser`, `http-read` or `http-action`. |
| `document` | Complete formula with a boolean `verified` output bound to a step. |
| `input` | All typed inputs for this run, including expected values for linked ports. |
| `bind` | Optional, nonempty object mapping input ports to an earlier stage and output. |
| `gets` | HTTP profiles only. The ordered list of exact GET permissions, each with `step` and `url`. |
| `post` | Required only for `http-action`. One exact `step`, `url` and JSON object `body`. |

In the [second stage](../examples/action-sequence/sequence.json), the link is `"bind":{"confirmed":{"stage":"finish","output":"verified"}}`. The checked output must have the same type as the receiving port. The runner compares it with `input.confirmed` and supplies the actual value only if they match. A mismatch returns a conflict before any call in that stage. This permits previously reviewed values. It does not authorize arbitrary URLs or payloads obtained from a remote response.

Every stage must return `verified=true` before the sequence advances, even if it has no outgoing links. For a read stage the predicate must have a data path from each GET. A scheduling dependency alone provides no evidence. Browser and HTTP action profiles retain their own rules about the final observation. These checks establish data flow. The host must still review what the predicate actually tests.

The [replies file](../examples/action-sequence/replies.json) also has schema 1. Its `stages` object maps each stage ID to its observations by local step ID. DOM observations are JSON booleans and GET bodies are strings. Do not add an observation for a click or POST. Replay checks the entire table before running any stage, including entries that may later be skipped.

## Python

```python
from pathlib import Path
from atomloom import Engine

folder = Path("examples/action-sequence")
engine = Engine("atomloom")
spec = folder / "sequence.json"
plan = engine.plan_action_sequence(spec)
result = engine.replay_action_sequence(
    spec, replies=folder / "replies.json", expect_scope=plan["scope_sha256"]
)
print(result["verified"], result.get("stopped_at"))
```

The same methods on `AsyncEngine` take the same arguments and must be awaited. Both accept paths or mappings and use private snapshots during each call. The scope covers the documents, inputs, links, exact permissions, order, plan hashes and browser scopes. Replies are intentionally outside the scope so several outcomes can be tested against one reviewed plan.

## Trusted Go host

```go
func run(ctx context.Context, spec []byte, reviewedScope, operation string,
    journal atomloom.Store, session webdata.BrowserDriver, api *webdata.HTTPPool,
    token string, authorize func(context.Context, string, string) error,
) (webdata.ActionSequenceResult, error) {
    return webdata.RunActionSequence(ctx, std.Registry(), spec, webdata.ActionSequenceOptions{
        Scope: reviewedScope, Operation: operation, Store: journal,
        Access: map[string]webdata.ActionStageAccess{
            "finish": {Revision: "browser-v1", Driver: session},
            "record": {Revision: "status-v2", Pool: api, Bearer: token},
        },
        Authorize: authorize,
    })
}
```

Use the module root as `atomloom` and its `std` and `webdata` packages. Register any additional trusted pure atoms consistently in planning and execution. Review `webdata.PlanActionSequence` in advance, then persist the approved scope independently of the submitted document. A manifest describes requested permissions. The host decides which exact targets, inputs and credentials are allowed. Keep secrets out of documents, operation IDs, revisions and outputs. Use an isolated browser session per stage and attempt. Enable `AllowGET` explicitly for browser stages with same-origin API reads. Close sessions and owned pools.

The host supplies an authorization callback. An empty step means the runner is checking stage access. The callback must check current grants, including expiry and revocation. The runner rechecks prerequisite stages at stage boundaries and before each subsequent dispatch. A named step identifies a concrete request. A refusal stops execution. The callback cannot undo a prior external action.

Use one durable store, stable operation ID and the same reviewed scope and access revisions on retry. Change the revision when the principal, grant or trust configuration changes. The root record pins every stage before the first request. Each guarded runner receives a separate stable operation ID. Recovery rereads state and rechecks the predicates. An earlier write may have succeeded even if the final read failed. Do not switch operation IDs to force a retry.

## Reading the result

- `verified=false` with no error means a formula returned false. The returned prefix includes that stage and `stopped_at` names it.
- An execution error returns only completed stages and, when available, the interrupted stage ID and its transport label in `interrupted_delivery`. A preflight rejection may have no prefix.
- `simulated` and `skipped` describe offline decisions. In live mode, `attempted` and `unknown` do not prove success. Check the verification output. A browser recovery can include `recheck=true`.
- A verified prefix describes observations during this run. External systems can change later. There is no distributed transaction, automatic rollback or guarantee of eventual delivery.
