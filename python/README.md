# Python SDK

This dependency-free SDK invokes a trusted local Go binary. It sends a
complete formula per call and does not require a server or a particular
assistant. For an offline local wheel build and an independent installation
test, see the [SDK smoke tests](../docs/sdk-smoke.md). The development wheel
does not include the CLI and is not a public package release.

## Choose a compatible CLI

Use a CLI built from the same checkout as the SDK for the examples below.
A core-only CLI can run some older portable JSON formulas, but that does
not make it a compatible host for the whole SDK. On the reviewed core-only
checkout, synchronous `validate` with inputs and `run` passed for
`examples/new-open-items`; the CLI did not support traced invocation or
the async capabilities request.

An invoke-v1 host can support selected calls such as `run_traced` without
providing the stock CLI commands. Check the host’s supported operations;
use the stock CLI for ordinary synchronous `run` and `validate`. The local
SDK wheel does not install either binary.

From the AtomLoom repository:

```sh
go build -o /tmp/atomloom ./cmd/atomloom
PYTHONPATH=python python3 - <<'PY'
from atomloom import Engine
engine = Engine("/tmp/atomloom")
print(engine.validate("examples/new-open-items/flow.loom.json"))
print(engine.check_app("examples/local-dashboard/app.json",
                       packs=["examples/local-dashboard/status.pack.json"]))
PY
```

Use `Engine.run(formula, inputs)` for execution. The formula can be a file
or a Python mapping. Calls have a deadline and use no shell. A failed
command raises `EngineError` with its structured code. For async Python use
`AsyncEngine`, described below.

```sh
PYTHONDONTWRITEBYTECODE=1 PYTHONPATH=python ATOMLOOM_TEST_BINARY=/tmp/atomloom \
  python3 -m unittest discover -s python/tests
```

## Inspect and replay a browser formula

Use the [browser example](../docs/browser.md) to see how the compiled
steps, targets, decision and result fit together. The SDK runs the local
CLI with supplied observations only. No driver or credentials are used.

```python
from pathlib import Path
from atomloom import Engine

engine = Engine("/tmp/atomloom")
folder = Path("examples/browser-action")
formula, inputs = folder / "formula.json", folder / "input.json"
view = engine.plan_browser(formula, inputs)
for action in view["actions"]:
    print(action["step"], action["atom"], action["url"], action.get("selector"))
result = engine.replay_browser(
    formula, inputs, replies={"ready": False, "check": True},
    expect_scope=view["scope_sha256"],
)
assert result["delivery"] == "skipped"
assert result["outputs"]["verified"] is True
```

The button was unavailable in this scenario, and the final observation
already matched. A successful observation does not prove that a click
happened. Read-only formulas have no delivery field.

Both methods accept file paths or mappings. They also support text formulas
from a file. A replay snapshots all three inputs, checks the resolved plan
and optional scope, then verifies the receipt against the same snapshot.
Each Boolean inspection needs exactly one reply. The scope covers the
compiled formula, arguments and targets. It stays the same when only
the simulated replies change. Use the same methods with `await` on
`AsyncEngine`. Only a separately authorized host can attach a driver.

For a mixed page and API check, use the same methods. GET step IDs take
UTF-8 response strings. The SDK verifies the ID of the final Boolean
predicate and its value in the returned checks.

```python
formula, inputs = folder / "api-formula.json", folder / "api-input.json"
plan = engine.plan_browser(formula, inputs)
result = engine.replay_browser(
    formula, inputs, replies=folder / "api-replay.json",
    expect_scope=plan["scope_sha256"],
)
assert result["checks"][plan["verification_step"]] is result["outputs"]["verified"]
```

## Replay HTTP workflows offline

Use `replay_http_sequence` for GET requests or `replay_http_action` for a
conditional JSON POST followed by a verification read. Both methods require
an explicit manifest and a complete set of GET replies. They always pass
`--replay` to the local CLI. They never request credentials, open a live
connection or create an operation store.

Save the four files from the [GET example](../docs/run-http-sequence.md#try-it-offline)
in a directory named `reads`. Save the files from the
[conditional POST example](../docs/run-http-action.md#try-a-complete-offline-run)
in a separate directory named `action`. Run this from their parent directory.

```python
from atomloom import Engine

engine = Engine("/tmp/atomloom")
values = engine.replay_http_sequence(
    "reads/check.loom", "reads/input.json",
    manifest="reads/allow.json", replies="reads/replies.json",
)
print(values["before"], values["after"])

receipt = engine.replay_http_action(
    "action/job.loom", "action/input.json",
    manifest="action/manifest.json", replies="action/replies.json",
)
print(receipt["delivery"], receipt["outputs"]["verified"])
```

Each argument accepts a local file path or a Python mapping. The formula
can also be a text `.loom` file. The SDK snapshots all four inputs in a
private temporary directory and removes it when the call ends. Use the
same arguments with `await AsyncEngine(...).replay_http_sequence(...)` or
`await AsyncEngine(...).replay_http_action(...)`.

The sequence command returns the formula's output object. Each visit to
the same URL needs its own step ID and reply, in execution order. An empty
body is valid. A missing reply fails the call.

The action command returns an `HTTPActionReceipt`. A delivery of
`"simulated"` means the formula enabled the POST. A delivery of `"skipped"`
means the condition was false. Always check `outputs["verified"]` separately.
It reports what the formula concluded from the last fixture. A false value
is a valid result. Replay cannot confirm the state of a live service.

The SDK checks the receipt fields, the order of the permitted HTTP steps
and the format of `plan_sha256`. For JSON formulas it also checks the full
set of returned step IDs and output names. To compare the receipt against
a previously reviewed plan, pass `expect_plan=reviewed_hash` to
`replay_http_action`. A mismatch raises `EngineError("conflict")` after
the offline run. A malformed receipt raises `EngineError("invalid_engine_response")`.

## Async protocol client

The `run`, `capabilities`, `validate` and `explain` methods of `AsyncEngine`
use the versioned local CLI protocol without temporary input files.
For example, call `await AsyncEngine('/tmp/atomloom').run(formula_object, inputs)`.
This profile runs pure computations. The host manages durable resume and
external effects. The HTTP replay methods use the private temporary directory
described above.


## Pinned formula packs

For a JSON formula that calls an operation from a reviewed local pack, pass
ordered `(path, sha256)` pairs to `run`, `validate`, or `explain`.
Dependency packs go first. The SHA-256 pin must come from trusted package
bytes; the Python client passes it to the local CLI, which verifies it
before compiling the formula. No dependency is downloaded.

```python
from atomloom import Engine

engine = Engine("/path/to/atomloom")
result = engine.run(
    "flow.loom.json",
    {"rows": [{"id": "sample", "amount": 3}]},
    pinned_packs=[("lookup.pack.json", lookup_pin), ("mapper.pack.json", mapper_pin)],
)
```

The [pinned-map fixture](../docs/applications.md#run-a-formula-with-a-pinned-local-pack)
provides reproducible source files and pins. The same keyword works with
`await AsyncEngine(...).run(..., pinned_packs=pins)`, `validate`, and
`explain`. Nonempty pins select the local file-based CLI commands, not a
protocol-1 extension. These calls accept a formula path or mapping and return
the same result shapes as `Engine` (for example, pinned validation returns
`hash` rather than a protocol envelope). As with `Engine.explain`, do not
supply inputs to pinned `explain`. Use reviewed local files and trusted pins.
The async subprocess, output, timeout, and concurrency limits still apply,
and temporary formula/input files are removed when the call ends. Calls
without pins retain the original mapping-only protocol interface.

## Read an existing worker queue

`Engine.queue_status(directory)` reads one published aggregate snapshot from
an explicitly selected, existing private queue on macOS, Linux, or FreeBSD.
For example, `engine.queue_status("/path/to/private-queue")["counts"]["queued"]`
reads the queued count. The typed result contains only state counts and
retained/retired totals and limits, not job data, IDs, node names, or tokens.
The operation neither creates nor advances a queue. A stored running count
is not a liveness check; missing or unsupported stores raise
`EngineError("source_unavailable")`. The SDK provides no submit or run
helper for queues.

`Engine.queue_result(directory, job)` reads one known job's successful
output, without re-running it. The typed response contains only the exact
job ID, `"succeeded"` status, and the stored result object. It preserves
signed 64-bit integers as Python integers. Unfinished jobs raise
`EngineError("temporary")`; unknown, pruned or unsuccessful jobs raise
`EngineError("source_unavailable")`. Treat the result as private data.

## Replay a reviewed local application

Use `Engine.replay_app(manifest, suite, pinned_packs=pins, lock=previous_lock)`
to run a suite through the local pure handler without opening a listener.
The ordered pins and prior local file emitted by `app-lock` are optional.
When provided, a changed lock fails rather than proceeding with replay.
A suite mismatch is a normal report with `passed: false` and 1-based
`mismatches`; successful transport alone does not mean the suite passed.
The report contains no request or response bodies. See the public
[pinned workbench fixture](../docs/applications.md#verify-pinned-composition-and-replay-its-handler).

Use `Engine.verify_app_lock(manifest, previous_lock, pinned_packs=pins)`
for a read-only comparison before running a replay. It does not run the
handler. Require `report["status"] == "unchanged"` when drift is a failure:
a well-formed changed app returns `"changed"` and the ordered categories
that differ (manifest, packs, operations, routes), without returning the
lock body. A lock is a comparison baseline, not a signature.

## Check a pinned local handoff

`Engine.verify_local_handoff(contract, candidate, oracle, job, review=review,
sha256=pin)` checks explicit local files against a separately supplied
review digest. It verifies the exact reviewed plan and runs only the pure
oracle cases, not the job. The result contains `review_checked`, the plan
and review digests, and the case count. This is verification evidence, not
authorization, a queue submission, or proof of correctness on the job input.
See the [synthetic handoff fixture](../examples/evaluated-worker-handoff/README.md).

## Draft-only typed fanout

Use the synchronous `Engine` with the native CLI and explicit local paths:

```python
draft = engine.synthesize_fanout("goal.json", "train.json", "validation.json",
                                 out="new-fanout.json")
checked = engine.verify_fanout("new-fanout.json", "holdout.json",
                               sha256=draft["artifact_sha256"])
```

The first call performs bounded search over pure operations and creates one
new frozen draft. It will not overwrite an existing destination. For a
separate review, provide the expected lowercase artifact digest from your
trusted freeze record; the native verifier checks it before reading the
holdout. A wrong pin raises `EngineError("conflict")`. A valid artifact
that misses a holdout returns `passed: False` and aggregate case counts.
Reports include no examples, formulas, timing, outputs or paths. Neither
method approves a draft, submits a job, calls a model, or promotes it to a
registry. Passing a synthetic holdout is not production approval.

`Engine.verify_fanout_receipt(artifact, receipt, artifact_sha256=...,
receipt_sha256=...)` inspects an existing detached receipt using **two
independently trusted pins**. It returns the exact recorded artifact, receipt,
plan and holdout digests and the all-passing case count, not the formula or
underlying examples. It neither creates a receipt nor reruns the holdout.
Do not accept a pin supplied only by the untrusted document it is meant to
verify. A pinned receipt does not authenticate an author or grant approval.

## Owner-local pure checkpoints

On supported Unix hosts, both `Engine` and `AsyncEngine` can operate a
private checkpoint store. Supply a previously reviewed plan digest and explicit
positive integer budgets. The source formula must still compile to the
same plan on each advance.

```python
run = engine.checkpoint_start(
    "private-store", "review-01", "flow.loom.json", "input.json",
    expect_plan=reviewed_plan_sha256, steps=100, bytes=65536,
    retries=2, timeout_ms=1500,
)
while not run["done"]:
    run = engine.checkpoint_advance(
        "private-store", "review-01", "flow.loom.json",
        expect_plan=reviewed_plan_sha256, revision=run["revision"],
    )
result = engine.checkpoint_result("private-store", "review-01")
```

Start saves the inputs without running atoms. Each advance commits at most
one top-level step. After a restart a new client can continue with the same
store, run ID, formula and trusted plan digest. The original input file is
no longer needed.

Both clients accept an optional `workers` keyword on `checkpoint_start`.
Choose an integer from 1 through 128. The store keeps that budget for
every advance, including after a restart. A parallel join still commits as
one step. Omitting `workers` leaves the CLI default of one and sends no
extra flag. An explicit value requires a CLI with `checkpoint-start --workers`.
Try the [two-worker shipping example](../examples/nested-parallel-restart/README.md#run-from-python).

```python
from atomloom import AsyncEngine

async def resume(binary, store, run_id, formula, reviewed_plan_sha256):
    client = AsyncEngine(binary)
    run = await client.checkpoint_status(store, run_id)
    if run["plan_sha256"] != reviewed_plan_sha256:
        raise ValueError("Different plan in the checkpoint store")
    while not run["done"]:
        run = await client.checkpoint_advance(
            store, run_id, formula, expect_plan=reviewed_plan_sha256,
            revision=run["revision"],
        )
    return await client.checkpoint_result(store, run_id)
```

Use `await client.checkpoint_start(...)` with the same arguments as the
synchronous example to start a new run. A second start with the same ID
raises `conflict`. Status is read-only. Retrieving outputs before completion
raises `source_unavailable`. Keep the store and outputs private.

## Wait for a typed event

Both clients also support [one-shot event runs](../docs/event-wait.md).
Use `event_arm` with a trusted pure plan, source, type and arrival window.
After authenticating the producer, submit its CloudEvents file with
`event_signal`. This queues the accepted input. A separate `event_tick`
executes it. Pass the reviewed `expect_plan` to all three calls and the
current `revision` to signal and tick. Read `event_status(store, run_id)`
after a restart and retrieve `event_result(store, run_id)` on success.
Replaying the same accepted envelope returns `accepted=False`. Changing
its data while reusing its ID raises `conflict`.

Event runs and checkpoints have separate lifecycles.
Neither API starts a listener or daemon. Canceling an asynchronous call
stops the local wait and reaps the subprocess. It cannot undo a committed
write or persist a cancellation. Read status before retrying a timed-out
or interrupted call. A stale revision cannot advance a run. Interrupted
pure work can repeat if its result was never committed.

## Draft-only backward expression search

`Engine.synthesize_expression(goal, train, validation, out=...)` searches
a bounded, pure, typed native operator catalog and exclusively creates the
named artifact. It returns only artifact and plan digests and the call,
candidate, and search-state counts. It does not execute caller jobs or
publish the draft into a registry.

`Engine.verify_expression(artifact, holdout, expected_sha256=...)` pins
the artifact to a trusted SHA-256 from the distinct freeze step before
the local CLI reads the holdout. It reports only how many independent
cases matched, missed, or failed checks. A valid nonpassing holdout
returns `passed: False`; an invalid pin raises `EngineError`. Verification
does not change the artifact, retry synthesis or approve anything.

## Run one exact pinned pure job locally

```python
from pathlib import Path

receipt = engine.run_pinned_worker_job(
    Path("reviewed-job.json").read_bytes(),
    expected_job="sample-id",
    expected_sha256=trusted_job_byte_sha256,
    expect_plan=reviewed_plan_sha256,
)
```

With an `AsyncEngine`, use `await async_engine.run_pinned_worker_job(...)`
with the same arguments and receipt schema. The async call uses the engine's
bounded concurrency and cancellation; cancellation returns no receipt and does
not imply execution was never started. Neither client retries.

Supply the exact immutable bytes and pins from a separate trusted review,
not a digest computed from unreviewed data as a substitute for approval.
The SDK sends those bytes to one fixed native command on stdin; the native
worker verifies the job digest, plan, pure profile and input contract.
No durable store, temporary SDK file, remote runner, retry or queue is used.
The returned receipt includes the explicit output object and both matching
pins, not proof of authorship or permission to execute another job.

### Inspect the connections and run the same plan

Both clients accept a JSON formula mapping or a complete local bundle.
The example uses the repository's offline fixture. Inspection calls the
protocol 1 `explain` operation once. Supplying inputs checks them without
running the formula.

```python
import json
from pathlib import Path
from atomloom import Engine

engine = Engine("/tmp/atomloom")
base = Path("examples/new-open-items")
formula = json.loads((base / "flow.loom.json").read_bytes())
inputs = json.loads((base / "input.json").read_bytes())
review = engine.inspect_formula(formula, inputs)
for step in review["steps"]:
    print(step["layer"], step["id"], step["targets"], step["inputs"])
print(review["outputs"])

# Run after reviewing the steps and input sources.
run = engine.run_traced(formula, inputs, expect_plan=review["plan_hash"])
assert run["outputs"]["count"] == 2
print([step["id"] for step in run["trace"]["steps"]])
```

`newOpen` and `oldOpen` read separate inputs in the first layer.
`delta` compares their outputs in the second layer. `size` counts the
difference in the third. A layer shows dependencies, including explicit
waits. Execution order comes from the trace.

Each input and output lists its kind and source. A constant has source
`literal` and its value stays out of the report. Each step lists possible
targets by branch and identifies nested formulas by their plan hashes in
`nested_plans`. The report covers the entry plan. It omits nested steps,
data values and selected runtime branches. Inspect the source document
alongside it when reviewing constants or operator parameters.

Use `await client.inspect_formula(formula, inputs)` and
`await client.run_traced(formula, inputs, expect_plan=review["plan_hash"])`
with an `AsyncEngine`. A supplied plan pin makes Go reject a changed plan
before executing a step. The pin covers the compiled plan only. Check input
values and execution permissions separately.

### Inspect authored Loom text directly

For an authored flat or named-bundle `.loom` document the SDK can report the
same entry wiring without asking the caller to first convert to portable JSON:

```python
source = """loom 1;
formula calibration;
input n: int64;
let adjusted = integer.add@1.0.0(left=$inputs.n,right=1);
output result=$steps.adjusted;
"""
review = engine.inspect_text(source, {"n": 5})
print(review["steps"], review["outputs"])
# Separately and explicitly run the reviewed plan, if desired.
assert engine.run_text(source, {"n": 5}, expect_plan=review["plan_hash"]) == {"result": 6}
```

`inspect_text(source, inputs=None, *, expect_plan=None)` does not read a path
or execute atoms. It uses the native compile then native explain for the exact
portable document and rejects a differing compiled-plan hash between the two.
An optional independent lowercase SHA-256 `expect_plan` must match the first
compilation before explain is requested. When supplied, input JSON is copied
before compilation and checked by the native engine without a run; values
are not included in the returned graph. The report and its coverage are
identical to `inspect_formula`: entry wiring and nested plan pins, not
complete nested bodies or runtime branch observations. A plan pin does not
pin input values or certify the source's provenance.

Use `await client.inspect_text(source, inputs, expect_plan=pin)` for the same
async API. Cancellation between compile and explain prevents the second
command. Both commands are inspection-only.

### Optional top-level execution trace

`Engine(binary).run_traced(formula_mapping, inputs)` or
`await AsyncEngine(binary).run_traced(formula_mapping, inputs)` runs one
pure protocol-v1 invocation and returns `plan_hash`, `outputs`, and
`trace`. The trace is an ordered list of completed top-level logical
steps (ID and output kind only). It contains no step values, timings or
nested executions and does not distinguish a cache hit from a dispatch.

A native execution failure raises `TracedRunError` (an `EngineError`)
with its completed prefix in `error.trace`; an execution that started
but completed nothing has an empty list. For a rejection before
execution, or when the native response cannot include a trace,
`error.trace` is `None`. A transport or malformed response raises the
ordinary `EngineError`. The SDK does not fall back or rerun on failure.
The traced method requires a trusted local executable supporting
invoke-v1 top-level run traces. It does not accept pinned packs, which
are outside that wire profile. See the
[custom Go runtime guide](../docs/sdk-smoke.md#custom-go-runtime-over-the-python-compatible-protocol)
for the invoke-only host. Ordinary synchronous `Engine.run` and
`Engine.validate` still require the corresponding stock CLI commands.


### Inspect a formula interface without execution

`Engine(binary).contract(formula)` and `await AsyncEngine(binary).contract(formula)`
return the same versioned input and output schemas as `atomloom contract`.
Pass a JSON formula mapping or local JSON formula path. Pinned packs use the
existing ordered local path and digest mechanism; the async client's unpinned
mapping uses protocol 1's `contract` operation. No operation accepts formula
inputs or executes steps. Structural schemas do not infer object internals.

### Compile .loom without running it

Both `Engine.compile_text(source)` and
`await AsyncEngine.compile_text(source)` accept in-memory .loom text
and return `formula` (canonical JSON), `plan_hash` and `contract`.
The pure protocol-1 operation is advertised as `compile_text`.
It rejects data, pack and approval arguments and cannot invoke an atom;
a separate explicit `run` is needed for execution. An older engine
may not advertise the operation. Requires a trusted local binary.

```python
compiled = engine.compile_text(source)
print(compiled["contract"]["output_schema"])
# Separate action: engine.run(compiled["formula"], inputs)
```


### Compound .loom documents

`compile_text` also accepts `loom bundle 1;`. For a bundle,
`compiled["formula"]` is a JSON envelope with its canonical `entry` and
all named `definitions`, rather than an entry that cannot run on its own.
The reported contract and plan hash describe the entry. Pass the returned
envelope to `run`, `validate`, `contract` or `explain` as usual. Both
synchronous and asynchronous clients support this in protocol 1.
This remains the pure profile: compiling a document never reads a
file or an external source, and local definitions cannot grant effects.

For a text file, read its contents and compile once. The synchronous
`run` method expects JSON when given a file path. From the repository
root, with `engine` set up as above, compare two shipping quotes.

```python
import json
from pathlib import Path

example = Path("examples/nested-parallel-restart")
bundle = engine.compile_text((example / "flow.loom").read_text(encoding="utf-8"))
inputs = json.loads((example / "input.json").read_bytes())
print(engine.run(bundle["formula"], inputs))
# {'express': {'cents': 750}, 'ground': {'cents': 525}}
```

Keep the complete `bundle["formula"]` when passing it to another client.
The entry references both branches, and each branch calls the same
`shipping.quote@1.0.0` definition. The [runnable example](../examples/nested-parallel-restart/sdk.py)
compares the result with `run-text` and can resume from a saved join.

### Restore editable source without running a formula

```python
compiled = engine.compile_text(source)
editable = engine.render_text(compiled["formula"])
assert compiled["plan_hash"] == editable["plan_hash"]
# Save editable["source"] as .loom to edit it in Studio.
```

The asynchronous equivalent is `await AsyncEngine.render_text(formula)`.
A bundle preserves nested definitions and dependency order. The local
pure protocol advertises this as `render_text`; the runtime validates the
original and reconstructed plans without executing them.

### Discover compatible atoms without running a formula

```python
page = engine.search_atoms(text="geo.", inputs={"polygon": "array"}, output="records", limit=16)
if page["next"] is not None:
    rest = engine.search_atoms(text="geo.", inputs={"polygon": "array"}, output="records",
                               limit=16, after=page["next"])
```

`AsyncEngine.search_atoms` has the same arguments and result. Use the same
filters and runtime when paging. Only native pure operations are shown.
The protocol advertises this as `atom_search`; the results are descriptors,
not formulas or permission to execute them.

### Measure a pure formula without returning its values

```python
document = engine.compile_text(source)["formula"]
stats = engine.measure(document, sample_inputs)
print(stats["native_calls"], stats["cache_hits"])
```

`AsyncEngine.measure` accepts the same arguments. This explicitly runs the
pure formula; use validation when nothing should run. On success the
result includes logical step count, native calls, cache hits and charged
output bytes. It does not include output values, labels or timings. The
protocol capability is `measure`; failed runs return no partial counters.

### Find reusable formulas by named input and output ports

```python
page = engine.search_formulas(
    [(manifest_path, trusted_sha256)],
    inputs={"csv": "string"},
    outputs={"rows": "records"},
    limit=16,
)
```

Use the same ordered pins and filters with `after=page["next"]` to continue.
The result includes all declared input and output ports and the exact
version, plan hash and manifest pin. The async client has the same method.
The clients inspect local manifests through the CLI; they do not run the
formulas, resolve remote packages, or infer that the matching formula
performs the desired business action.

If you have selected a specific result, export the same compiled plan:

```python
selected = page["operations"][0]  # Choose this only after reviewing its full ports.
portable = engine.export_formula(
    selected["key"], [(manifest_path, trusted_sha256)], expect_plan=selected["hash"],
)
inputs_and_outputs = engine.contract(portable)
```

The export is compile-only. It embeds used definitions, verifies the
portable plan against the selected hash and rejects a different compiled
plan. The document can be opened in Studio, or run separately after
review. The asynchronous client has the same compile-only method.

### Map local request aliases to reviewed workflow IDs

Use `atomloom.intent_aliases.IntentAliases` for a small, host-maintained
alias table. It is not a general language parser, and it cannot discover,
choose among ambiguous matches, compile, approve, or execute formulas.

```json
{
  "schema": 1,
  "aliases": [
    {"text": "найди изменения между выгрузками", "workflow_ids": ["snapshot-reconciliation"]},
    {"text": "проверь циклы в графе задач", "workflow_ids": ["dependency-cycle-audit"]},
    {"text": "проверь расхождения", "workflow_ids": ["snapshot-reconciliation", "dependency-cycle-audit"]}
  ]
}
```

```python
from atomloom.intent_aliases import IntentAliases

# alias_bytes holds the JSON above. reviewed_formulas is the same trusted
# collection of ReviewedFormula records you use with select_reviewed.
aliases = IntentAliases(alias_bytes, reviewed_formulas)
pending = aliases.resolve("Проверь расхождения.")
assert pending.status == "clarify"
selected = aliases.resolve("Проверь расхождения.", choice="dependency-cycle-audit")
assert selected.workflow_id == "dependency-cycle-audit"
```

Matching trims outer whitespace, lowercases, and removes one final period.
It does not infer meanings, split requests, or treat words as wildcards.
Unknown text returns `no_match`; an invalid choice cannot select a workflow.
Results include only known IDs, not request text. The parser rejects unknown
fields and IDs, duplicate aliases after normalization, and duplicate choices.
It accepts at most 64 KiB, 128 aliases, 256 UTF-8 bytes per phrase, and four IDs
per alias. Add aliases by updating the JSON, without changing formulas or
plan pins. Before execution, use the existing typed review and plan-pin checks;
an alias match alone conveys no authority.

### Review local Arazzo imports

`Engine.import_arazzo` and the corresponding `AsyncEngine` method compile
the [supported offline Arazzo subset](../examples/arazzo-pure-import/README.md).
Supply three explicit local files, a literal source alias and a workflow ID:

```python
review = engine.import_arazzo(
    "workflow.json", "source.json", "mapping.json",
    source_alias="./fixture.json", workflow_id="arithmetic",
)
```

The review result includes a pure canonical formula, plan hash, and fingerprints
for the three files. It does not fetch a source or run a step. After independent
review, supply the expected plan hash and new typed sample to obtain an
editable Studio workspace in memory:

```python
workspace = engine.import_arazzo_workspace(
    "workflow.json", "source.json", "mapping.json",
    source_alias="./fixture.json", workflow_id="arithmetic",
    expect_plan=reviewed_plan_sha256, sample="sample.json",
)
```

An invalid plan pin is rejected before the sample file is read. Formula and
sample text are returned exactly as the native command emits them, preserving
signed 64-bit integers without JavaScript rounding. The SDK does not save,
serve, run, or approve the workspace.

### Read a local JSON Lines result stream

`atomloom.jsonl_stream.read_jsonl_frames(stream, max_records=N)` reads a
caller-owned blocking binary stream from the separate
[`run-jsonl` command example](../examples/pure-jsonl-stream/check.py). It validates
and yields one provisional `{"index": ..., "outputs": {...}}` record at a
time, preserving signed 64-bit integers. Complete iteration requires a single
terminal count matching the ordered records and then EOF. Only then is the
reader's `complete` flag true. Stopping early leaves it false; malformed or
truncated streams raise a sanitized `EngineError`.

The helper reads at most 1 MiB per frame and accepts an explicit 1 to 1,000,000
record cap. It does not spawn, wait for, or close a process or stream. If a
process produced the stream, verify its successful exit separately before
treating any provisional records as final. This is not transactional delivery.

For an artifact handoff rather than a live pipe, let the caller run the
separate `run-jsonl-file` command with a new file in a trusted private
directory. [The local file-publication checker](../examples/pure-jsonl-stream/check_file.py)
shows the pinned command. Check the CLI's successful exit before opening
the exact file, then validate every record and require `reader.complete`:

```python
from atomloom.jsonl_stream import read_jsonl_frames

with published_file.open("rb") as source:  # after a checked successful CLI exit
    reader = read_jsonl_frames(source, max_records=2)
    for row in reader:
        handle_provisional(row["outputs"])
    if not reader.complete:
        raise ValueError("incomplete result")
```

The SDK deliberately does not launch this command or retry it. If a producer
was interrupted and its exit status is unavailable, publication may already
have happened. Inspect the destination before deciding what to do next.

### Inspect all verified candidates for a typed goal

If a reviewed choice is ambiguous, use
`atomloom.reviewed_catalog.inspect_reviewed_candidates` to see which local
candidates actually passed the same type and plan checks:

```python
shortlist = await inspect_reviewed_candidates(engine, reviewed_formulas, goal, sample_inputs)
for candidate in shortlist.candidates:
    print(candidate.formula_id, candidate.plan_sha256)
```

The shortlist is ordered by formula ID and contains only verified IDs and
plan pins, plus separate rejected IDs and sanitized reasons. It never emits
formulas or sample values and neither chooses nor runs a candidate.
`select_reviewed` still reports ambiguity rather than choosing one.

When an analyst explicitly chooses a shortlist entry, the stock CLI can check
and prepare it as an editable Studio workspace without running it:

```python
from atomloom.reviewed_catalog import prepare_reviewed_workspace

# chosen is the ReviewedCandidate explicitly selected by the analyst.
workspace = await prepare_reviewed_workspace(
    engine, reviewed_formulas, goal, sample_inputs, choice=chosen
)
```

The result contains the selected ID, reviewed plan pin, exact v1 workspace bytes
and their SHA-256 pin. The workspace includes the original formula and the
sample inputs: treat it as potentially sensitive, unlike the shortlist. The SDK
uses a private temporary file for the native compile-only check and does not
save a destination file, run a formula, or grant approval. If you choose to save
the bytes and open them in Studio, review edits separately; old pins do not
approve an edited workspace.
To compare two explicitly chosen drafts, use a compatible stock CLI and
`Engine.compare_drafts_split(contract, incumbent, candidate, regression, fresh,
expect_incumbent=..., expect_candidate=..., expect_contract=...,
expect_regression=..., expect_fresh=...)` (POSIX for the synchronous client).
`AsyncEngine` accepts the same arguments. Supply independently reviewed
compiled plan pins and the exact byte pins of the contract and both oracle
files. Both plans must compile as pure and match before any case executes.
The command decodes the exact checked file bytes. The report contains only
separate aggregate counts and plan identities, not input values or outcomes
per row. At most 64 cases total. It does not certify fresh data is unseen,
choose a winner, approve or promote either plan. Older CLI versions are
not used as a fallback.

## Cancel a waiting or queued local event

Use a compatible stock CLI that includes `event-cancel`; the old
`local_event` capability alone does not establish that this command exists.
Both clients require the host-owned store path, run ID, current revision,
and independently reviewed exact plan pin:

```python
canceled = engine.event_cancel(
    store, run_id, formula_path, revision=current_revision, expect_plan=reviewed_plan_sha256,
)
# AsyncEngine supports the same arguments: await async_engine.event_cancel(...)
```

This is an explicit before-dispatch operation, not active worker
interruption or undo. The SDK issues one command. It does not retry or
read status automatically. If the caller is canceled, times out or cannot
read a reply, a commit may still have occurred. Explicitly read
`event_status` for the same store and run, then compare the bound plan hash,
status and revision before deciding what to do. A stale revision or racing
tick cannot be assumed to leave the run waiting.

## Inspect an app's enforced request fields

```python
from atomloom import app_guarded_record_ports

report = engine.app_contract("app-v2.json", lock="app-v2.lock.json")
route = next(row for row in report["routes"]
             if (row["method"], row["path"]) == ("POST", "/vintages"))
decisions, = app_guarded_record_ports(route)
print(decisions.name, decisions.max_items, decisions.fields)
# decisions 16 (('decision_unix', 'int64'), ('quarter', 'string'))
```

`AsyncEngine.app_contract` returns the same contract; await it before
projecting the route. The projection is immutable and works on the
already returned dictionary, without any subprocess or application
invocation. Version 1 generic record inputs return no guarded ports.
This describes the stock route's pre-dispatch validation; the projection
alone is not a validator, lock check, or authorization to invoke it. The
[BEA v2 fixture](../examples/bea-vintages-app/README.md) generates the
example manifest locally without network calls.


## Compare two locked app contracts without running either

Use the same stock CLI revision that supports `compare-app-contracts`.
Supply each reviewed revision's manifest, lock, independently trusted lock
SHA-256, and optionally its own dependency-first list of pinned packs:

```python
from atomloom import LockedAppRevision

baseline = LockedAppRevision(before_manifest, before_lock, before_lock_sha256, before_packs)
candidate = LockedAppRevision(after_manifest, after_lock, after_lock_sha256, after_packs)
diff = engine.compare_app_contracts(baseline, candidate)
# AsyncEngine: diff = await async_engine.compare_app_contracts(baseline, candidate)
```

One native compile-only command verifies both locks and returns detached
method/path and reason codes. Structural drift is separate from plan changes
on shared routes. A same-shape plan may behave differently; inspect the
changes and use a separate reviewed replay where needed. The report does not
establish behavioral or backward compatibility, grant authority, or activate
anything. No route is run and neither client retries automatically.

### Review a pinned shortlist across fixture families

`Engine.review_draft_families(contract, cases, candidates)` and the matching
`AsyncEngine` method take explicit local file paths and an ordered sequence of
2–4 `FamilyReviewCandidate(formula, plan_sha256)` entries with independently
reviewed compiled plan identities. Each method calls the stock local
`review-draft-families` command once. It returns a frozen `FamilyReviewReport`
with typed fold summaries: ordinal, exact calibration and held counts,
status, and the selected plan for an evaluated fold if any. The SDK checks
reply structure, identities, skip semantics and evaluation totals before
returning it. No case values, labels, documents or overall winner are returned.

The [standalone example](../examples/draft-family-review/README.md) illustrates
a pooled 3–2 result that scores 0/5 under family exclusion. A tie or no eligible
plan does not run that fold's held family. Fold stability is finite evidence,
not a fresh-data attestation, semantic independence test or permission to
promote anything. There are no network calls, implicit writes or retries.

### Submit with identity and cancel before claim

Both `Engine` and `AsyncEngine` offer
`queue_submit_with_identity(directory, job_file)`, an explicit local write
returning a detached `QueueSubmissionIdentity`. Retain that receipt: it binds
the compiled plan and exact task without carrying inputs or lease tokens.
The ordinary CLI submission receipt and the SDK read-only status API are
unchanged.

For a known local job, call
`queue_cancel_before_claim(directory, submission, attempt=0)` before its first
claim. For a retrying job use the explicitly observed **consumed** attempt
from `queue_job_status`, not the number of the next attempt. The native command
can refuse if a worker claimed it first, if an identity or attempt changed,
or if the job is terminal. It never stops a running worker, even on an
expired lease. The SDK validates the detached cancellation receipt before
returning it; it does not retry, discover jobs, or issue any additional
commands. See [local Worker operations](../docs/worker.md).

If a call is canceled, times out or loses its response, a local write may
already have committed. Use read-only status on the known job ID to reconcile
before taking another action. Status does not recover a lost identity receipt.
No authority is granted by the fingerprints, and normal terminal cleanup is
not secure erasure of prior committed history.

### Recover a local queue identity without submitting again

With a compatible local CLI, both Engine variants support
`queue_check_job(job_file)` to preflight a pure job and return a detached
`QueueCheckedJobIdentity(plan_sha256, task_sha256)`. It neither creates
nor changes a queue. On Unix, keep those exact lowercase pins to check
whether the same job already exists in an owner-local store:

    identity = engine.queue_check_job("reviewed-job.json")
    match = engine.queue_match_job(
        "owner-local-store", "known-job",
        expect_plan=identity.plan_sha256, expect_task=identity.task_sha256,
    )
    print(match.status, match.attempt)

`AsyncEngine` uses the same methods with `await`. A match is limited to a
committed snapshot, not a lease, submission acknowledgement or guarantee
of later progress. Missing stores and jobs report `source_unavailable`;
a different plan or task reports `conflict`, including same ID and plan
with different inputs. Neither method returns a job payload or claims,
runs, retries, or cancels a job.

## Draft a cache pair from in-memory source

```python
draft = engine.draft_cache_pair(
    portable_json_text,
    source_sha256=reviewed_source_sha256,
    plan_sha256=reviewed_plan_sha256,
    first="accepted",
    second="audit",
)
```

Use the same arguments with `await AsyncEngine(...).draft_cache_pair(...)`.
The SDK sends the exact UTF-8 portable JSON source via stdin to the local
CLI; it creates no formula file or temporary working directory. Pins
identify the input bytes and compiled plan independently, so changing a
newline requires a new byte pin. The source is capped at 256 KiB.

The immutable `CachePairDraftReport` has status `review_only`. The SDK
checks the source pins, step names, draft byte digest and two CACHE
controls in the reply. This is a compile-only proposal, not an
execution result or proof of cache performance. It neither runs nor
applies the draft. The explicit `.formula` value can retain source
literals; do not log or publish it automatically. It is excluded from
the report's standard representation. The receipt parser accepts up
to 2 MiB; the synchronous transport applies this bound after collecting
stdout, while the async transport bounds collection itself.


## Sequences

Use `plan_action_sequence` and `replay_action_sequence` on `Engine` or `AsyncEngine` to inspect connected browser and HTTP formulas offline. The [sequence guide](../docs/action-sequence.md) explains typed links, pinned inputs and early stops.

### Extract one reviewed output without running it

Use `Engine.derive_output_draft` or `await AsyncEngine.derive_output_draft`
with an explicit local flat `.loom` path and independently reviewed source
and compiled-plan SHA-256 pins:

```python
draft = engine.derive_output_draft(
    "examples/caption-timing-summary/flow.loom",
    source_sha256="2c3449cd332bf3c72ead238392f30fe44a3462d111234c67db5cbf9ec31c8534",
    plan_sha256="025540c591b386f4354dc1423f8b735b5ee705d69d148137f090be2a2c3aff1d",
    output="overlap_count",
    name="caption_overlap_only",
)
# Read the portable Loom text and the new draft_plan_sha256 before use.
print(draft.formula)
```

Both methods return an immutable `OutputDraft` from one trusted native
compile-only CLI call. Python forwards the explicit path; it does not open
or write source or sample files, choose an output, execute a draft, create a
method or retry it. The original must be pure throughout and have a
step-bound selected output. The draft retains that output's inputs and
dependency closure, including explicit `after` checks, and preserves kept
literals but not comments. A dropped branch may previously have failed or
validated another input. This extraction is not a proof of whole-formula
equivalence; execution or sharing is a separate caller decision. Older
binaries may not know the command.

### Read a final checkpoint result with explicit selectors

`Engine.checkpoint_result_pinned(store, id, expect_plan=plan, expect_revision=revision)`
and the corresponding `AsyncEngine` method read one existing local snapshot and
return `CheckpointPinnedResult`. The SDK checks the exact final ID, plan and
revision and preserves signed 64-bit result values. The result is available
through `.result` but omitted from the receipt's representation. The existing
`checkpoint_result` method is unchanged.

These selectors do not bind input values or distinguish two stores. Choose
the intended trusted store independently and keep the returned result private.
The method does not advance a checkpoint, create a store, or authorize a run.

### Check a reviewed app request without running it

Use `Engine.app_check_request(manifest, "POST", path, inputs, lock=lock,
lock_sha256=lock_pin, expect_plan=route_plan)` or the same method on
`AsyncEngine`. Pass any explicitly reviewed dependency packs using the
same `pinned_packs` option as `app_invoke`. The local native command
checks the pinned route, typed inputs and record guards and returns
`AppRequestAdmission` with only status, method, route and plan fingerprint.

`admitted` means the body passed those checks. It does not authorize a
request, establish transport readiness, guarantee runtime resources, or
mean that the formula ran successfully. This method never invokes an app
handler, starts a listener or falls back to execution.

### Read a task-bound checkpoint without advancing it

Both clients support `checkpoint_task_status(store, id, expect_plan=plan,
expect_task=task)` and `checkpoint_task_result(store, id, expect_plan=plan,
expect_task=task, expect_revision=revision)`. They require a stock native
binary with the separate task-bound checkpoint profile. They issue one
local read command each and never start, retry or advance a checkpoint.

Status is metadata only. A result requires the exact final revision; the
returned output is excluded from the receipt's representation. Use the
separately trusted store, plan and task. The task hash identifies the
reviewed logical task, not a particular store, user or authorization.


## Fold a saved JSONL file (POSIX)

`Engine.fold_jsonl(formula, seed, records_file, expect_plan=pin, max_records=10_000)`
runs one trusted local `fold-jsonl` process. A successful result has only
`records` and `state`; it is returned after a single receipt, EOF, and a
successful process exit. Zero records return the seed. No provisional state
or progress is returned.

Pass an owner-controlled local regular input file (not a pipe, symlink or
Python stream), and keep the file unchanged during the call; the SDK does
not verify file immutability. The SDK checks the initial file size and
streams through an owned descriptor, not a Python buffer. Native limits
remain 64 MiB total input, 64 KiB per line and reducer state, 100,000
records, and 30 seconds after admission. The SDK process timeout also
applies (use e.g. `Engine(binary, timeout=35)` if you need the full native
window). The reducer must be pure; this is not a background run,
persistent checkpoint, or exactly-once effect interface.

### Build a private Worker job from a saved Studio Workspace

On POSIX, use a stock CLI with `workspace-job` support:

```python
job_bytes = engine.build_workspace_job(
    "reviewed.workspace.json",
    expect_workspace=reviewed_workspace_sha256,
    expect_plan=reviewed_plan_sha256,
    job_id="review-01",
    max_attempts=2,
)
```

The bytes contain the formula and sample inputs. Treat them as private. The SDK
returns the exact JSON file contents (including the final newline). It neither
saves nor submits the job and runs no formula. If you choose to save it, use a
new file in a private directory, then use `queue_check_job` before separately
reviewing submission. The stock CLI performs Worker admission; the SDK checks
the returned envelope and bounds the local process's reply and runtime.

### Prepare the next Workspace from a reviewed result

On POSIX, `Engine.build_next_workspace(workspace, result=result_file,
expect_workspace=workspace_sha, expect_plan=plan_sha, expect_result=result_sha,
output="registry", input="previous")` returns the exact private Workspace
JSON bytes, including their final LF. Await the same method on `AsyncEngine`.
Supply two local file paths; the result file is raw `run-workspace` output,
not a Studio Preview response. The stock CLI checks all three pins,
validates the declared input/output types and carries one structured
value into the selected input. Pins bind bytes or plan identity, not
provenance, approval or a successful earlier run.

The result can contain private samples and literals. Nothing is saved,
executed, submitted, or retried by this method. Save separately only
where you intend to keep the resulting Workspace.


## Detach an independently reviewed named definition

Use a compatible stock CLI and call
`engine.derive_definition_draft(source, expect_source=..., expect_entry_plan=...,
operation="local.select_bound@1.0.0", expect_definition_plan=...)`.
`AsyncEngine` accepts the same arguments. The synchronous client uses the
bounded POSIX subprocess collector. Obtain the source pin from the exact
bundle file bytes, the entry plan pin from compiling that bundle, and the
definition plan pin from separately reviewed source or the exact named
section in Studio. The bundle's entry contract alone is not a child pin.

The SDK checks the exact closed receipt and invokes its existing compile-only
API on the returned source, checking the selected plan hash again with the
same trusted engine. This is not independent engine validation. Neither
command runs atoms, writes an output file or uses a provider, and there is
no fallback to older CLI modes. The frozen receipt holds editable source,
including any literals that survived detachment. Review those before sharing.
See [the synthetic example](../examples/definition-draft/README.md).


## Add a reviewed definition to a bundle without installing it

`engine.import_definition_draft(bundle, definition, profile="v1", expect_bundle=...,
expect_entry_plan=..., expect_source=..., expect_definition_plan=...,
operation="local.capacity@2.0.0")` uses the stock local CLI on POSIX.
`AsyncEngine` accepts the same arguments. Choose `v1` for a standalone flat
Loom file or `v2` for a bundle with its statically reached helper definitions.
There is no fallback or automatic version selection. Supply the exact SHA-256
of both local files and their separately reviewed compiled plan hashes.

The SDK checks a bounded, immutable receipt and rechecks both source files
against their original byte pins before the same trusted engine compiles
the original, incoming and combined source again. It checks the unchanged
main plan, the exact merged definition set, and the imported named plan. This is not independent
engine verification. No formula runs, no output file is written, and no
existing calls are switched to the new version. Source text may retain
private literals. See [the flat](../examples/definition-import/README.md)
and [nested](../examples/nested-definition-import/README.md) examples.


## Read a named definition contract from its original bundle

`engine.definition_contract(bundle, expect_bundle=..., expect_entry_plan=...,
operation="local.select_bound@1.0.0")` takes a local authored bundle path
and requires the exact file-byte SHA-256 and the reviewed entry plan SHA-256.
`AsyncEngine` has the same method; the sync collector uses POSIX pipes.
Use a compatible stock CLI. The call never executes a formula and does not
return its source, literal values, or input data.

The returned immutable report includes `contract.input_schema`,
`contract.output_schema`, and the selected `contract.plan_hash`. Review
these before passing the selected pin to `derive_definition_draft`.
The hashes identify content; they do not approve it. See
[the synthetic example](../examples/definition-draft/README.md).


## Prepare a reviewed Workspace as one local JSON API method

`engine.build_workspace_app(path, expect_workspace=..., expect_plan=...,
output="amount")` returns the exact stock CLI manifest bytes for one
`POST /api/run` method. Use `bundle=True` only for an authored Loom bundle;
the CLI verifies that all declared helpers participate in its pure closure.
`AsyncEngine` accepts the same arguments. The synchronous collector uses
POSIX pipes. The call does not write a file, start a listener, invoke the
method, deploy, or claim an app lock has been created. Use a compatible
local CLI; unsupported options are not retried in another mode.

The Workspace's example inputs are not embedded. The full formula and its
literal constants remain in the artifact, so review before sharing. To
run the exported method later, separately review and lock the manifest
using the documented local AppHost commands.


## Prepare exactly two reviewed local JSON API methods

Set up two `WorkspaceAppMethod(name, workspace, expect_workspace, expect_plan,
output)` values, one for each flat Workspace. Call
`engine.build_workspace_app_pair("reviewed_app", first, second)`; the async
client accepts the same arguments. Names are distinct lowercase identifiers
with at most 32 ASCII letters, digits, or underscores, starting with a
letter. The result is the exact stock manifest bytes for two
`POST /api/v1/<name>` JSON methods, sorted by method name.

Each workspace byte hash, compiled plan hash, and selected output is
checked by the stock CLI. Samples are omitted; formula literals remain.
This command does not save or lock a file, open a listener, or invoke a
method. The synchronous collector uses POSIX pipes. There is no fallback
to one-method export. See [the stock example](../examples/two-method-workspace-api/README.md).


## Audit blind paired relations on reviewed drafts

`engine.audit_draft_relations(contract, policy, roster, blind, expect_policy=...,
expect_roster=..., expect_blind=...)` sends one explicit operation to the
stock CLI; `AsyncEngine` accepts the same arguments. Supply independently
reviewed exact file SHA-256 pins. The reviewed roster pins the contract and
the exact candidate plans. It includes source, not paths the SDK discovers.
The native evaluator verifies the roster, policy and candidate plans
before opening the blind file. It executes only the fixed pure local
workload. The synchronous collector uses POSIX pipes.

The immutable report contains one-based candidate and pair ordinals and
closed results: pass, mismatch or incomplete. It does not repeat source,
case inputs, output values, labels or pins. If a pair is incomplete for
any candidate, native-call counts are unavailable for all candidates
(`None`); zero in a complete run remains a real count. Counts are not
timings, rankings, or proof of general correctness. Nothing is promoted
or published. See [the synthetic audit](../examples/draft-relations-reconciliation/README.md).

### Evaluate a reviewed two-axis grid

`Engine.audit_int_literal_grid(request, incumbent, *, expect_request, expect_file,
expect_incumbent)` (also awaitable on `AsyncEngine`) invokes the stock local
`audit-int-literal-grid` command once. Supply exact SHA-256 pins for the request
and incumbent bytes and the reviewed incumbent's compiled plan. This **runs**
the bounded pure plans against calibration cases; it is not compile-only.
The request declares two axes and the run/step budgets. See
[`examples/audit-int-literal-grid`](../examples/audit-int-literal-grid).

The immutable report contains sorted exact integer values, plan identities and
counts. It does not return candidate source, case payloads or a winner. These
counts describe the pinned calibration cases, not independent holdout behavior.
The SDK does not repeat the evaluation, retry, write artifacts or authenticate
the supplied pins. Timeout and async cancellation use the existing bounded
local subprocess transport; they return no partial report. Sync pipe collection
uses the existing POSIX transport.

`Engine.draft_int_literal_grid(request, incumbent, report, *, expect_request,
expect_file, expect_report, expect_incumbent, first, second)` (also awaitable
on `AsyncEngine`) is **compile-only**. Pin the three exact files and the reviewed
incumbent plan; give both signed int64 values in the request's axis order. The
stock command verifies the chosen row's plan and returns the detached formula
as exact editable JSON bytes in the immutable `IntLiteralGridDraft.formula`.
The SDK checks the closed receipt and does not read files separately, run cases,
compile again, rank candidates, save the draft, or promote it. The trusted CLI
checks plan identity; report pins are not evidence of provenance or scores.

`Engine.draft_workspace(formula, inputs, *, expect_file, expect_plan,
expect_inputs)` (also awaitable on `AsyncEngine`) packages a reviewed
standalone canonical JSON formula and a separately selected JSON-object sample
into exact editable Studio Workspace bytes. Both file SHA-256 pins and the
compiled plan pin are mandatory. The SDK verifies that the returned embedded
texts match the file pins. The trusted stock CLI rechecks the pure compiled
plan and sample types without running the formula. There is no default sample,
file write, automatic import, retry, or provenance check. The returned bytes
contain the complete formula and sample; keep them private when either is
private. Sync collection uses the existing POSIX transport.

`Engine.reference_draft_workspace(artifact, fresh, sample, *,
expect_artifact, expect_fresh, expect_sample, expect_plan)` (also awaitable on
`AsyncEngine`) calls the stock `reference-draft-workspace` command exactly
once. Supply independently reviewed SHA-256 pins for the frozen source-bound
reference artifact, the fresh oracle file, the selected JSON-object editor
sample, and the expected compiled plan. Unlike ordinary `draft_workspace`,
this command **executes the bounded pure formula on its fresh verification
cases** before admitting the editor sample. The sample is type-checked, not
executed. A failed verification or stale pin returns no Workspace.

The SDK does not separately open these files, rerun the verification, compile
the returned formula again, save, promote, import or dispatch it. It validates
the closed Workspace v1 reply, exact sample hash and bounded UTF-8 JSON
formula (64 KiB reference artifact cap) and input (512 KiB) shapes, preserving the native byte representation. The
four-field Workspace has no independent plan receipt; plan/source identity
and the ordered artifact/fresh/sample gates rely on the trusted stock CLI.
The caller may separately use the compile-only `check_workspace` API after
explicitly saving the returned bytes. Integrity pins and successful fresh
cases do not establish authentic provenance or general performance.
Timeout/cancellation uses the local subprocess transport, with no retry or
partial Workspace. Sync collection uses POSIX. Keep the returned complete
formula and sample private as appropriate; see the stock
[`examples/runtime-procedural-replay`](../examples/runtime-procedural-replay).

`build_app_lock(manifest, *, expect_manifest, pinned_packs=())` on
`Engine` or `AsyncEngine` returns exact native App Lock bytes. The trusted
CLI checks the explicitly pinned manifest before compilation and checks
any ordered pack pins. Save the lock explicitly if you want to keep it.
`verify_pinned_app_lock(manifest, lock, *, expect_manifest, expect_lock,
pinned_packs=())` compares both independently pinned files and reports
`unchanged` or `changed` with the changed categories. A valid `changed`
result is not an exception; require `unchanged` when equality matters.
The original unpinned sync `verify_app_lock` is unchanged. Neither new
method starts an app, invokes a handler, writes files, or authenticates
the supplied pins. Sync pipe collection uses the existing POSIX transport.

`export_app_openapi(manifest, lock, *, expect_lock, operation_ids=False,
pinned_packs=())` on either engine returns the stock OpenAPI 3.1.0 document
as exact JSON bytes, including signed int64 bounds and the final newline.
Build or obtain the reviewed lock first, then supply its exact SHA-256.
The native command checks the lock bytes and requires its manifest, pack,
operation and route identities to match the compiled app. It does not start
a server or dispatch a handler. The SDK supports the stock projection
(with optional native operation IDs), not the separately reviewed input
schema extension. It does not import, follow references in, or write the
document. This describes a local structural contract, not authenticity
or a compatibility guarantee. Sync pipe collection uses POSIX.

`export_app_route_workspace(manifest, target, sample, *, lock, lock_sha256,
expect_plan, pinned_packs=())` on either engine reopens one reviewed pure
JSON POST route in Studio's Workspace format. Pass exact UTF-8 JSON object
bytes (maximum 256 KiB) as the new sample. No request is sent to the route.
The trusted local CLI checks the lock and selected plan, refuses unsupported
guarded or multi-output routes, and compiles the portable formula without
executing it. The SDK returns exact JSON bytes and verifies that its embedded
sample bytes match what you supplied. It does not save, open, call, or publish
anything. HTTP guards and original formatting are not exported. Reachable
literal values and your sample remain in the Workspace; keep it private
when either is private. Synchronous export requires POSIX pipe selectors;
it refuses before spawning on non-POSIX platforms. Async export uses the
existing asyncio subprocess transport. This export was tested on macOS;
Linux and Windows runtime support were not verified by these tests.

### Hand a pinned Lab split to Studio without evaluating it again

Both engines' existing `compare_drafts_split` methods still evaluate the
pinned plans once and return the same typed scores. The result's
`receipt` retains the exact native JSON bytes, including the final newline.
Save those bytes explicitly (do not convert the dataclass back to JSON) to
open them under Studio's «Открыть отчёт Lab». The report contains counts
and plan identities, not formula source or case payloads.

For an existing exact receipt, use
`verify_draft_split_receipt(receipt, *, expect_receipt, expect_incumbent,
expect_candidate)`. This local Python function checks the separately reviewed
SHA-256, both plan identities, native framing, and score consistency. It
takes bytes and never opens a file, invokes the CLI, or runs a test. This
is byte identity and structural checking, not authenticity, evidence of
which suites were used, or approval to select/promote a formula.

### Compare admission for reviewed local app routes

`Engine.compare_app_request_admission` and its `AsyncEngine` counterpart take
one local schema-1 suite path (`{"schema":1,"inputs":[ ... ]}`), one POST route
path, and explicit baseline/candidate manifest and lock paths. Pass reviewed
raw lock SHA-256s as `expect_baseline_lock` and `expect_candidate_lock`, route plan
SHA-256s as `expect_baseline_plan` and `expect_candidate_plan`, and the raw suite
SHA-256 as `expect_suite`. The trusted local CLI verifies manifests against
their locks and admits at most 32 cases (256 KiB suite; 64 KiB per compact case).

The immutable report contains exact bindings, counts, and one status per input
ordinal (admitted by both, baseline only, candidate only, or neither). It
returns no case values, handlers are not dispatched, and it starts no server.
Agreement on the supplied cases is not evidence of API compatibility or
handler behavior. The synchronous bounded subprocess collector requires POSIX;
use a trusted stock executable, as with other local SDK commands.

### Explicit same-store WATCH to Worker admission

Both `Engine` and `AsyncEngine` provide `watch_tick_enqueue_worker` when
the installed CLI supports `watch --once --enqueue-worker`. This is separate
from ordinary `watch_tick`: it requires a reviewed pure schedule plan, a
trusted local compiled Worker JSON document (or portable JSON bundle), its
reviewed plan hash, and an explicit attempt count (1–16). Supply the original
initial and configuration paths if used by the schedule. The CLI uses its stock local queue
configuration (local-a/local-b, 20-second lease, 1-second retry delay); this
method does not configure a remote pool or change the queue's policy.

```python
tick = engine.watch_tick_enqueue_worker(
    state_dir, schedule_path,
    every_seconds=1800,
    expect_plan=schedule_plan_sha256,
    worker_document=compiled_worker_json,
    expect_worker_plan=worker_plan_sha256,
    worker_attempts=2,
    initial=initial_json,
    config=config_json,
)
receipt = tick["record"].get("worker")
if receipt is not None:
    identity = engine.queue_match_job(
        state_dir, receipt["job"],
        expect_plan=receipt["plan_sha256"], expect_task=receipt["task_sha256"],
    )
```

Async callers use `await` on the corresponding methods. Each explicit call
attempts at most one due slot. A successful slot and its local queue admission
are committed by the native CLI in one Store transaction; a failed slot has
an `error` and no new Worker receipt. A `ran: false` receipt describes the
unchanged previous committed admission, not a fresh job or a live queue
status. The pure schedule's result must be the validated Worker input object.

The SDK checks the closed response shape, deterministic admission job ID,
expected Worker plan pin and task-pin format. It preserves the native state
and result bounds: the initial object may be independently bounded at 128 KiB
for failed-first slots; a successful or preserved state/result pair shares that
same budget. The native schedule binding
pins its plan, period, supplied configuration/initial contents, and Worker
document, plan and attempt policy. This is not an independent attestation
that the Worker computed a correct result. The method never starts a daemon,
claims a job, contacts a remote Worker, or runs the queued Worker. To execute
a trusted job, the owner explicitly invokes `atomloom queue-run`; use
`queue_result_pinned` with the persisted pins to read a completed result.

A timeout, cancellation or lost reply may occur after a commit. The SDK does
not retry automatically. Repeat an explicit identical tick to inspect/recover
the same committed slot if it is still current; if another slot is already
due this may commit a later slot. Use the admission pins to check the actual
queue state, and do not equate admission with completion or external effects.

### Explicit bounded foreground WATCH + Worker service (POSIX only)

`watch_worker_service` on both `Engine` and `AsyncEngine` invokes the
trusted stock native CLI **once**, using a dedicated owner-private Store.
It supplies absolute local paths (including the initial and config JSON
files and compiled Worker JSON document), both reviewed lowercase
SHA-256 plan pins, integer interval seconds, Worker attempts (1–16),
fixed node (`local-a` or `local-b`), and absolute attempted-slot target
(1–32). The SDK does not pre-open or create those user-selected paths;
native code verifies the route and durable binding.

```python
report = engine.watch_worker_service(
    "/absolute/private-service", "/absolute/schedule.loom",
    every_seconds=2, initial="/absolute/initial.json",
    config="/absolute/config.json",
    expect_plan=schedule_plan_sha256,
    worker_document="/absolute/worker.loom.json",
    expect_worker_plan=worker_plan_sha256,
    worker_attempts=2, node="local-a", max_slots=2,
    wall_timeout_seconds=60,
)
```

The caller-selected finite wall timeout must be positive and at most
300 seconds; it is separate from the ordinary engine timeout. Async
callers also retain the existing semaphore/queue timeout. The returned
`WatchWorkerServiceReport` is a closed terminal counts object only,
including failed schedule slots and terminal rejected/canceled Workers.
The SDK checks exact integer counts and sums, not individual job
provenance, output values, external outcomes or remote health. Use
explicit pinned result reads for individual known jobs.

The owned-process transport requires the host's SIGCHLD disposition to
be default and refuses any other disposition before spawning. The caller
must not install auto-reaping (including SA_NOCLDWAIT), reap these
children outside the SDK, or change that signal disposition during an
active service call; if the host cannot provide this ownership contract,
do not use this method. The SDK does not modify global signal settings.

The command owns a new local POSIX process group; on timeout, interruption
or task cancellation, cleanup sends group TERM, allows 1.25 seconds of
grace, then sends group KILL if necessary before reaping the direct
process. Async cancellation (including repeated cancellation) waits for
its bounded collector cleanup; it does not release its engine slot
early. This grace and OS process reaping are additional to the requested
wall timeout. No implicit retry, background daemon, remote service or
automatic resume is started. Cancellation, timeout, native error or
lost reply can occur after a durable admission or claim committed; none
means rollback or absence of work. If needed, the owner explicitly calls
the same binding again with sufficient wall timeout for lease recovery;
a completed target is replayed by native without another attempt.

### Reuse an explicitly pinned pure local app process (POSIX)

For repeated calls to **one or two JSON POST methods** of an unchanged reviewed
local app, opt in to `PureAppSession`. This is a synchronous, private stdio
connection using the existing bounded MCP profile, not a daemon or HTTP port.
The separate CLI flag `--pure-tool NAME POST PATH PLAN_SHA256` checks the
entire reachable native plan for purity and zero declared capabilities before
reading any client frames. The native flag also supports a pinned JSON GET method; the Python profile deliberately allows POST only. Do not mix it with legacy `--tool` flags. Existing
`Engine`, `AsyncEngine`, and legacy MCP entry points are unchanged.

```python
from atomloom import PureAppMethod, PureAppSession

with PureAppSession(
    "/absolute/path/to/atomloom",
    "/absolute/path/to/app.json",
    "/absolute/path/to/app.lock.json",
    expect_binary=trusted_build_sha256,
    expect_manifest=reviewed_manifest_sha256,
    expect_lock=reviewed_lock_sha256,
    methods=[PureAppMethod("calculate", "/api/run", reviewed_plan_sha256, "int64")],
    timeout=10, max_calls=32,
) as session:
    # No formula is run by construction or the initialization/roster handshake.
    first = session.call("calculate", first_input)
    second = session.call("calculate", second_input)
```

Pins must come from a trusted, independently reviewed build and app. The SDK
checks the explicit binary file, canonical lock bytes and expected manifest
identity. Supply the separately reviewed output kind (the lock records the output name, not its kind). The discovered schemas must match locked input kinds and the reviewed output kind; each reply must match its validated native output schema, including guarded objects/records, and both JSON copies. Native startup checks the exact lock again, rebuilds and compares
the manifest and all its plan/route identities, and then serves the selected
pure methods from that in-memory application. No alternate path, pack loading,
automatic recompile, network listener, or retry is provided. Use only trusted
caller-controlled immutable local paths (including their parent directories)
through startup: a preflight SHA is not an atomic guarantee against changing
a path before the OS executes it. A peer on the private pipes is the trusted
child, not a separately authenticated remote service.

A session is single-use and confined to its creating thread. Use the context
manager so close is explicit. There is only one outstanding call. The native
frame limit is 256 KiB; the client allows at most 252 calls after three
initialization frames, and rejects non-int64 numbers, duplicate JSON fields,
malformed Unicode and mismatched structured/text results. A well-formed native
tool refusal raises `EngineError` without retrying and the session can still be
used; transport/protocol failures, deadline or interruption retire the process
and cannot trigger a replacement or replay. After any ambiguous failure, a
caller must explicitly create a new session and decide whether to submit a new
call. A pure computation that timed out is not proof it never ran.

The timeout bounds the initial pipe handshake and each call, separately;
caller-controlled local-file hashing and OS process startup/reaping are not
hard real-time bounded. Closing first sends EOF, then at most 0.5 seconds to
wait, then terminate with at most 0.5 seconds before kill and OS reap. The
trusted native direct child has no helper/worker processes. POSIX with default
SIGCHLD disposition is required; the caller must not externally reap the
child or change that disposition while the session owns it. This opt-in mode
does not alter global signals or other SDK transports.

This avoids repeated CLI startup and compilation for suitable repeated pure
workloads; it does not imply a fixed speedup, universal async/remote support,
or exactly-once effects.

For asyncio callers, `AsyncPureAppSession` exposes the same pinned profile via
`async with` and `await session.call(name, inputs)`. The dedicated single owner
thread invokes the same sync transport and decoder; no process or worker is
started by construction. Use it only on one event loop, with one outstanding
operation. Concurrent call/close attempts are refused rather than queued.
Do not mutate input objects or caller-controlled paths during an operation.
The event loop must remain alive until the async context is closed.

Cancellation of startup or a call permanently retires the session, even if
a valid reply was ready at cancellation. The owner thread checks cancellation
between bounded local hash reads and at most 50 ms between pipe polls, then
closes/reaps its own process. The async task propagates cancellation only after
terminal cleanup, including when canceled repeatedly. Local file/OS I/O and
kernel reaping are not hard real-time bounded. No retry, replay, or replacement
process is created. A tool-level refusal remains distinct from cancellation.
Call `await session.aclose()` or exit the context; after cancellation, close is
idempotent on the owning loop. The synchronous session and one-shot AsyncEngine
remain unchanged.

### Compile-only Lab literal candidates

The synchronous and asynchronous clients expose the same bounded typed report:

```python
from hashlib import sha256
from pathlib import Path
from atomloom import Engine

goal = Path("goal.json")
report = Engine("/path/to/atomloom").literal_chain_candidates(
    goal, expect_goal=sha256(goal.read_bytes()).hexdigest())
for candidate in report.candidates:
    print(candidate.id, candidate.operations, candidate.plan_sha256)
    # An explicit caller action may export candidate.formula_json unchanged.
```

For a two-input typed expression-tree goal use `literal_expression_candidates`; on
`AsyncEngine` await the same method. Both accept optional `expect_catalog` to
pin the native catalog digest. The native example goals are in
[examples/literal-chain-lab](../examples/literal-chain-lab/) and
[examples/literal-expression-lab](../examples/literal-expression-lab/).
The SDK verifies the exact bounded goal file and its pin, strict closed native
receipt, goal/catalog metadata, bounds, operation list and raw UTF-8 formula
SHA-256. A candidate's native plan SHA-256 is a claimed compiler identity
from the trusted CLI, not an independent Python compiler; use the native
`contract` command over the exact formula bytes to recheck it.
The immutable `LiteralCandidateReport` contains catalog and goal SHA-256,
search-state count and up to eight immutable `LiteralCandidate` objects. Each
has exact formula JSON bytes, formula and plan SHA-256, ordinal ID, and
operation sequence. The bytes are never reserialized, so signed 64-bit
literals remain exact. Generation compiles only: it does not execute cases,
score, select, promote, publish, deploy or change any editor. Review and
evaluate candidates separately before a caller explicitly chooses one.

The opt-in `test_literal_candidates_sdk.py` native test compares both SDK
clients with stock CLI reports and independently checks each exact compiled
formula's plan hash using `contract`. Supply `ATOMLOOM_LITERAL_TEST_BIN`,
`ATOMLOOM_LITERAL_TEST_BIN_SHA` and `ATOMLOOM_LITERAL_TEST_EXAMPLES` to run it.
