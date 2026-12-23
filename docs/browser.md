# Inspect a page, click once and check the result

A browser formula lists its own page, selectors, labels, decision and final
observation. The public Go runner compiles the same document for inspection,
offline replay and a driver-backed run. The regular runner has no browser
capabilities. Run `atomloom browser-atoms` to see the exact profile. The
`operations` map links each versioned atom key to the wire operation used
by the planner. Editors can check each action against this map, including
the two inspections that share the same capability and port types.

## Inspect the example without a browser

From the repository root, with the built CLI on PATH, run

```sh
cd examples/browser-action
atomloom browser-plan formula.json --input input.json
atomloom run-browser formula.json --input input.json --replay replay.json
```

The [example](../examples/browser-action/formula.json) exposes these ports.

| Atom at 1.0.0 | Inputs | Result | Capability |
|---|---|---|---|
| `browser.open_page` | `url` string | Exact current URL, string | `browser.navigate` |
| `browser.button_ready` | `url`, `selector`, `text` strings | A single visible, enabled button matches, bool | `browser.inspect` |
| `browser.click_if` | Same target and `enabled` bool | Delivery label, string | `browser.click` |
| `browser.text_matches` | `url`, `selector`, `text` strings | A single visible element has the expected text, bool | `browser.inspect` |
| `http.get` | `url` string | Response body as UTF-8 text, string | `network.get` |

The plan lists the resolved action arguments in order. The formula hash
identifies the compiled graph. The scope hash also covers the inputs and
resolved actions. Recheck the scope whenever an input changes. Neither hash
identifies a person or authorizes a driver.

Replay takes a JSON object mapping each DOM inspection step ID to a Boolean
and each GET step ID to a response body string (up to 1 MiB).
Opening the page is simulated. The runner computes the click decision from
the formula. A missing or extra reply fails validation. Changing `ready` to
`false` skips the click. Changing `check` to `false` makes `verified` false
even if the click was simulated. Replay accepts no driver or store.

## Check an API after a click

The [second document](../examples/browser-action/api-formula.json) opens
the item page and reads a snapshot with `http.get`. Pure atoms check that the
revision matches and the item is open. The click needs both the snapshot
check and a matching button. The final GET independently checks the revision
and state. These commands run in `examples/browser-action`.

```sh
atomloom browser-plan api-formula.json --input api-input.json
atomloom run-browser api-formula.json --input api-input.json --replay api-replay.json
```

For the read-after-action contract and negative cases, the native Go tests
in `webdata/browser_api_test.go` use a controlled HTTP fixture and a test
browser driver. They are not Chromium evidence for a server-side update.
The standalone reference driver does not submit service requests.

## Run against a real, disposable local page

The [smoke test](../examples/browser-action/smoke.py) starts a loopback
server on a free port. It runs the built CLI in separate processes with a
private ledger. Each process opens its own Chrome profile. The first sees
the counter change to one. On the same operation ID, the second sees the
original page and reports a failed check without a second click. Lost
acknowledgment and recheck without re-dispatch are covered by the native
`TestBrowserLostAcknowledgment` injected-driver test, not a real Chrome
crash.

From the repository root, the first command runs fake protocol tests with
no browser or network. The second requires preinstalled Playwright and
system Chromium, a working Chromium sandbox, and a separately verified
disposable runner that confines egress to the owned fixture and cleans up
all child processes. The live CLI requires the native file store on
macOS, Linux or FreeBSD. Browser interception is not a network sandbox.

```sh
python3 -IB examples/browser_driver/test_driver.py -v
python3 -IB examples/browser-action/smoke.py /absolute/path/to/atomloom --isolated-runner
```

The command used by the tests has this shape. The operator reviews the
plan and its inputs, chooses the driver and supplies the scope separately.

```sh
atomloom run-browser formula.json --input input.json \
  --allow-scope REVIEWED_SCOPE_SHA256 --operation STABLE_OPERATION_ID \
  --store PRIVATE_LEDGER --python /absolute/path/to/python3 \
  --driver /absolute/path/to/examples/browser_driver/driver.py
```

Only use trusted local executables and HTML fixtures you control. The driver
runs as ordinary Python code with the caller's OS permissions. Its path
and the interpreter come from the CLI operator. No field in the document
selects a program. The supplied CLI and
[example driver](../examples/browser_driver/README.md) allow only a local
HTTP fixture at `127.0.0.1` with an explicit port and the exact `/item` path.
The driver fetches the fixture bytes once and renders them in a new
private Chromium context. It does not attach to a signed-in browser,
follow redirects, offer arbitrary navigation or submit a server action.

## Host contract

Pass the same trusted registry to `webdata.PlanBrowser` and
`webdata.RunBrowser`. Each call forks its bindings before installing
session handlers. The base registry stays unchanged, including on errors.
Start with `std.Registry()` and
`webdata.Register(r)` for CLI parity. For a live session the host supplies
a private `BrowserDriver`, the reviewed scope, a stable operation ID,
a transactional durable store, and an `Authorize` callback. The callback
runs immediately before each driver call, including the last observation.
The host must pin its subject, session, origin and permissions independently.
Use separate stores for separate trust boundaries. Never pass cookies,
credentials or executable code in formula inputs.

The profile permits up to twelve actions in one dependency chain. These
include one navigation and at most one conditional click. Pure computation
does not count against this limit. The URL, selectors and text come from
inputs or literals. Each
inspection and click takes the page URL from the open step. The click's
Boolean must depend on the last matching button inspection. An enabled
click with a negative inspection is rejected. The driver rechecks the exact
target immediately before clicking. In a DOM-only document the final
`browser.text_matches` observation must directly supply `verified`.
A read-only page check may omit the button and click. Nested plans,
implicit ordering, repeated browser controls and other capabilities are
rejected before driver access.

Mixed documents have up to eight GETs after navigation. Each address
must be a literal or a direct input on the same scheme and authority
as the page. Every GET before a click must feed its decision. Every GET
afterwards must feed the Boolean `verified` output, as must every GET in
a read-only document. The last action must be a GET. The plan identifies
the check in `verification_step`. An ordering edge alone is insufficient.
The author still defines the actual predicate. Review its meaning along
with the endpoints and button target. Mixed documents may export only
Boolean results and the click's delivery label.

Go hosts must explicitly set `BrowserOptions.AllowGET` for a live mixed
run. The browser driver receives DOM commands only. AtomLoom uses its
own HTTP transport, checks both the browser action authorization and
any `WithHTTPAuthorization` policies on every GET and rejects redirects.
It sends no browser cookies. A host can supply an HTTPS-only bearer via
`BrowserOptions.Bearer` and use `HTTPPool.RunBrowser` to reuse a connection
within the same trusted profile. Invalidate the pool on access changes.
Keep the store and operation identity bound to the intended subject. The
CLI permits live reads only on the same local fixture as the page.
Neither an HTTP credential nor a driver can accompany replay data.

| Field | Interpretation |
|---|---|
| `mode` | `replay` uses fixtures. `live` uses the selected driver. |
| `delivery` | `simulated`, `skipped`, `attempted` or `unknown`. Absent on read-only plans. |
| `checks` | Replay only. Actual Boolean results of the top-level steps, including pure conditions. No intermediate text, objects or live page values are exported here. |
| `recheck: true` | The runner reused the original delivery record and could only observe the page. |
| `outputs.verified` | The final DOM match or API predicate for this run. A true predicate cannot establish who caused the observed state. |

Before the first navigation in a click workflow, the runner reserves the
operation against the complete scope. Interrupted attempts can consume an
operation even before a click. The core guard records the click intent
before dispatch. A lost response cannot cause a retry. A recheck returns
the original delivery label or `unknown` and observes the page again.
If the driver becomes unavailable the run may fail without a final
observation. Reuse the same ID and intact store to check again. Changing
the ID, replacing the store or losing the ledger can defeat this protection.

To continue in a different system after verification, see [Link verified actions across systems](action-sequence.md).
