# Inspect an HTTP formula before execution

A Go host can show the exact atom versions, dependencies and possible
requests before it has a credential or a response fixture. Use
`webdata.PlanHTTPSequence` for one to eight GETs. Use
`webdata.PlanHTTPAction` for a conditional JSON POST between reads.
Both functions compile the formula without running atoms, making network
requests or opening a journal.

## Inspect a proposed change

This formula requests a change only when the first read returns
`pending`. A second read checks whether the service now reports `done`.

```go
source := []byte(`loom 1;
formula change;
input state: string;
input action: string;
let before = http.get@1.0.0(url = $inputs.state);
let needed = logic.equal_string@1.0.0(a = $steps.before, b = "pending");
let commit = http.post_json_if@1.0.0(url = $inputs.action, body = {"next":"done"}, enabled = $steps.needed);
let after = http.get@1.0.0(url = $inputs.state) after commit;
let check = logic.equal_string@1.0.0(a = $steps.after, b = "done");
output verified = $steps.check;`)

const state = "https://example.invalid/state"
const submit = "https://example.invalid/submit"
input := al.Inputs{"state": state, "action": submit}
opts := webdata.HTTPActionOptions{
    Gets: []webdata.HTTPGet{
        {Step: "before", URL: state},
        {Step: "after", URL: state},
    },
    Post: webdata.HTTPPost{Step: "commit", URL: submit, Body: al.Inputs{"next": "done"}},
}
preview, err := webdata.PlanHTTPAction(std.Registry(), source, input, opts)
if err != nil {
    return err
}
for _, request := range preview.Requests {
    fmt.Println(request.Step, request.Method, request.Conditional)
}
```

The request list shows the possible network calls in dependency order.

```text
before GET false
commit POST true
after GET false
```

Use `preview.Steps` for the complete sequence, including `needed` and
`check`. For a graph view, read `preview.Plan.Nodes`. Each node provides
its atom descriptor, dependencies and control settings. The output contains
port types and step names. The host keeps its input values, permissions and
operation ID separate.

## What the checks cover

* Supply a fresh trusted registry for every call. Add pure extensions such
  as `webdata.Register` if the formula uses them. The planner registers its
  own HTTP descriptors and rejects duplicate registrations.
* The host supplies the exact HTTPS permissions in compilation order.
  The same validators check the origin, step IDs and graph during execution.
  Action plans require the final read to feed the Boolean `verified` output
  through data references. Review the predicates in the source as well.
* Pass `nil` as input to inspect port types alone. Pass `al.Inputs{}` to
  validate an empty input object. `InputsChecked` records whether the host
  supplied values for validation.
* Omit `Bearer`, `Replay` and `Store`. The planner rejects those execution
  settings. For actions, an optional `PlanHash` must match the compiled
  plan. An optional `Operation` must have a valid ID.
* A conditional GET has an assertion. A false assertion stops execution.
  A conditional POST checks `enabled`. When false, the run skips submission
  and proceeds to the final read.

Planning leaves expressions unevaluated. At dispatch, the guard compares
each resolved URL and the JSON body to the host permissions. A successful
preview alone grants no access. The plan hash identifies the compiled
formula. Review the host permissions and inputs separately before using
the hash for [live execution](http-action-go.md).

See the [sequence example](run-http-sequence.md) for a read-only manifest
and the [tests](../webdata/http_plan_test.go) for comparisons with offline
replay.
