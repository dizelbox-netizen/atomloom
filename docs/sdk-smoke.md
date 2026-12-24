# Independent SDK consumer smoke tests

Run from a trusted candidate checkout on a Unix-like host. Use Go 1.25 or
newer, and CPython 3.10 or newer with a working `venv` module, pip, setuptools
61 or newer, and wheel already installed for the Python build. The Go module
cache must already contain the dependencies for building the CLI. These tests
do not fetch dependencies, connect to a service, or write into the checkout.

```sh
sh scripts/smoke-go-sdk.sh
sh scripts/smoke-python-sdk.sh
# To select local toolchains explicitly:
GO=/path/to/go sh scripts/smoke-go-sdk.sh
GO=/path/to/go PYTHON=/path/to/python3.11 sh scripts/smoke-python-sdk.sh
```

- **Go:** A new module in a temporary directory depends on the candidate via
  an explicit local replacement, with workspaces disabled. The module starts
  with an empty registry, registers its own typed, pure and versioned trim
  operation, compiles a formula and checks two distinct outputs, including
  the empty string. No consumer-specific code is added to AtomLoom.
  A second authored `.loom` formula composes the consumer atom with stock
  `text.concat@1.0.0`. Its authored and portable plans must have identical
  hashes and exact results; duplicate registration cannot shadow a handler.
  Stock rejects the consumer operation, and the consumer's snapshot rejects
  the wrong version and denies a Read plan at its explicit pure gate.
  Compile and admission must dispatch nothing. These are trusted in-process
  Go handlers, not a dynamic Studio loader or plugin sandbox.
- **Python:** Build a fresh Go CLI, build a wheel from staged SDK sources
  and install it non-editably in a fresh virtual environment without an
  index. From outside the checkout, confirm the imported SDK is under
  `site-packages` and call the real CLI through protocol 1 from the asynchronous client. Verify
  `9223372036854775807` remains an exact Python integer and bad atom
  names and versions raise a structured SDK error instead of succeeding.
  The installed synchronous and asynchronous clients agree on validating,
  explaining and running a formula against two exactly pinned local packs.
  The asynchronous check also rejects reversed pack dependency order.
  An additional [synthetic assistant preview source](../examples/python-assistant-preview/preview.py)
  checks explicit task selection, typed validation and a pure run from the
  installed wheel. It does not test a live assistant.
  The wheel does not contain or download a Go binary.

## Release acceptance

Record the candidate revision, Go/Python versions and OS/architecture,
then run the core build, race tests, vet, golden examples, and both consumer
checks. Separately verify any downstream application on the same revision.
A local offline pass is not a public release: before distribution, decide
licensing and supported targets, verify CI and artifacts on those targets,
and explicitly authorize publication. These checks do not cover native
Windows shells, remote Go module resolution, registry availability, a
long-lived service process, or any live assistant integration. Do not assume
a package with the same name on a registry is this SDK.

The opt-in command `sh scripts/check-cross-build.sh` builds the CLI
offline for Intel macOS, Linux amd64/arm64 and Windows amd64/arm64;
it passed on macOS arm64. These are compilation checks, not native
acceptance. Windows currently lacks the private durable file store used
by `watch`, `event-*` and `queue-*`; those commands are unavailable there. Verify
the core CLI, local worker and Hub on native Windows before claiming
support. In particular, the Windows Hub uses a different file-opening
implementation from Linux.


For isolated Linux execution in an already running local Docker engine,
run `sh scripts/check-linux-container.sh unix:///path/to/docker.sock`.
It builds the CLI offline for the local engine's architecture and tests
an exact signed integer through the pure protocol in a scratch image.
A second check arms, signals and ticks a synthetic event in separate
processes using a private temporary filesystem inside the container.
It verifies plan pinning, stale-revision rejection, repeat delivery and
exact result recovery. A third check submits a portable bundle to the
local Worker queue, reads the exact MaxInt64 result and confirms a second
worker does not claim the completed job.
The smoke does not pull images, mount host volumes or open container
networking. It passed in Linux arm64 userspace on the development Mac;
this does not establish separate-device operation, a long-lived service,
or Windows runtime support.

The Linux check also opens a public Studio workspace, verifies its plan, and
runs it in a separate container process against two exact revisions. A stale
plan must be refused. No personal workspace or host mount is used.

Use `atomloom local-features` (or `Engine.local_features()` /
`await AsyncEngine.local_features()`) to detect local facilities before
selecting a transport. The report describes features compiled into the
selected binary, not a running service, usable store, trusted endpoint,
or permission to run actions. The pure protocol's capabilities remain
separate from these local commands.

On platforms with the native private queue store, the installed SDK
suite also reads an aggregate with `Engine.queue_status` from an
explicitly designated synthetic store. The test checks that no data or
state bytes are changed and that a missing path stays absent.

`Engine.queue_status_at(directory, at=...)` and
`await AsyncEngine.queue_status_at(directory, at=...)` additionally verify
an explicit timestamp and the lease/retry count partitions. They only
classify the current snapshot, without dispatching, renewing or changing
jobs. The installed-wheel test preserves a nanosecond timestamp across
sync and async calls and checks unchanged store files.

The installed SDK suite also reads one exact successful job via
`Engine.queue_result` in the synthetic queue, checking both signed
int64 boundaries and that the read leaves state bytes unchanged.

For an opt-in local reproducibility check, run
`GO=/path/to/go PYTHON=/path/to/python3 sh scripts/check-repro-build.sh`.
It stages the main module's Go compiler inputs and embedded resources,
then uses two source paths and two empty build caches. Both native builds
must be byte-identical and pass an exact integer smoke test. The check
passed on one macOS/arm64 host with Go 1.27.2. It does not establish
cross-host reproducibility or sign or publish a binary.

Add `--report` to emit one schema-1 JSON receipt on stdout only after
both builds and both native smoke checks succeed. Progress and failures
go to stderr. The receipt records `source` (main-module build input count
and manifest SHA-256), `build` (Go version, native target and build settings),
`artifact` (identical binary SHA-256 and size in bytes), and `native_smoke`
(the pure atom signature and exact signed int64 result checks). It contains
no source paths or formula values. This covers the staged compiler inputs,
not the full checkout, and is not a receipt for the full local gate,
cross-target execution, or a release.

For a separate native-only acceptance check, run
`python3 scripts/check-native-workbench.py /path/to/atomloom --expect-os darwin`
(or select `linux` or `windows` on that native host). Use a trusted local
CLI binary; the runner does not build, install, or download it. The CLI
must evaluate the pinned synthetic workbench from paths with spaces and
Cyrillic characters and match the full exact result. Success produces a
JSON receipt with the detected platform, tested binary digest, critical
duration 14 and four ready waves. This tests one pure workflow, not Worker
or other platform features.

The optional local `sh scripts/report-release-readiness.sh` builds the
native CLI, counts its actual versioned atoms and executes the bundled
synthetic examples. It reports the module's declared Go minimum separately
from the installed compiler, detects Windows feature stubs from source,
and records root license/notice filenames if present. It does not test
native Windows, verify the declared minimum toolchain, choose a license,
or publish an artifact.

`Engine.replay_formula` and `AsyncEngine.replay_formula` accept three
local paths and two independent expected hashes. The typed report exposes
positions and bounded outcomes, not case values or handler diagnostics.
The isolated SDK gate stages the same reviewed replay fixtures as the CLI.
See the [CLI replay checker](../examples/pinned-formula-replay/check.py).

`Engine.replay_app` is also tested from the installed wheel. The
pinned-workbench fixture runs without a socket and checks three expected
responses, an exact off-by-one mismatch, and rejection of stale lock
or invalid package bytes. It reports aggregate outcomes, not request
or response bodies.

The installed wheel's `Engine.verify_app_lock` test additionally
checks unchanged and changed categories against the native pinned app,
rejects a wrong pin and verifies that the prior lock is not rewritten.
This interface only compares local metadata: it never listens or
runs handlers.

## Custom Go runtime over the Python-compatible protocol

Embed `github.com/dizelbox-netizen/atomloom/protocol` in a statically
linked executable, register trusted Go atoms, and route the executable's
`invoke` command to `protocol.Adapter{Atoms: registry.Snapshot()}.Invoke`.
The stock executable uses the same protocol adapter; formula ports, exact
versions, JSON limits, and structured failures do not change. The adapter
advertises only pure atoms and compiles with no nonpure authority. An
installed Python SDK can select a different trusted executable explicitly;
this does not load plugins into the stock executable.

Go atom implementations are trusted code running in the host process.
A pure descriptor and the formula policy are not a sandbox for a Go
implementation; do not register third-party executable code you do not trust.

The installed-wheel gate includes the [external custom runtime fixture](../examples/custom-go-protocol/README.md).
It checks two exact versions, both signed int64 boundaries, distinct plan
hashes, rejection of a registered Read atom, and isolation from the stock CLI.

For a host that accepts **only** the `invoke` command, use the async
client's `capabilities` and `validate` methods and either client's
`run_traced` for a plan-bound run. Ordinary synchronous `Engine.validate`
and `Engine.run` use stock CLI subcommands and do not work with such a
host. An isolated local test installed the SDK from the staged Python
source and checked both traced clients against a host with only two
pure synthetic operations. Exact signed int64 endpoints matched;
wrong plan pins and unknown operation versions returned errors.
This test did not start a server or run Studio, MCP or a store.

## Select a reviewed formula without executing it

Use `TypedGoal`, `ReviewedFormula` and the async `select_reviewed` helper
from `atomloom.reviewed_catalog` against a trusted, explicitly chosen
local `AsyncEngine`. The host supplies a bounded in-memory catalog, an
explicit intent identifier, exact input/output port maps, and the
expected source and compiled-plan digests from its own review process.
The selector snapshots the input, checks the declared input shape, and only
calls the pure `validate` and `explain` protocol operations.

One verified formula returns `review_candidate` metadata with its
identifier and plan digest. Zero matches return `no_match`; multiple
qualified plans return `ambiguous` without a preferred candidate. A stale
candidate may be reported separately from an invalid catalog or failed
engine connection. Neither the lookup nor the pins authorize or run a
formula, and the selector returns no original formula or data values.
This API does not infer natural-language intent or contact a provider.

The installed-wheel test compares an unavailable exact atom version
with the pinned public new-open-items formula under the same typed goal.
It verifies an exact nested int64 while a guard prevents any run request.

The [review-only assistant handoff source](../examples/reviewed-assistant-handoff/preview.py)
uses the installed SDK to match a typed goal, then independently verifies
its intended job bytes against the same reviewed plan. A modified int64
input can still match the typed goal but fails the exact local review.
The example never submits a job or opens a queue.

### Draft-only typed fanout from Python

The installed wheel tests `Engine.synthesize_fanout` and
`Engine.verify_fanout` on the separate public example files. The first
writes a new explicitly selected local draft and returns its artifact and
plan digests. The second accepts the independent artifact pin and separate
holdout and returns integer outcome counts, not source, input rows,
timings or actual results. Malformed responses and mismatched pins fail
closed; a well-formed wrong oracle instead reports a non-passing result
without changing the frozen draft. Neither method submits, wraps, promotes
or approves an operation.

### Counters for composed formulas

The installed SDK verifies `Engine.measure` and `AsyncEngine.measure`
against a portable bundle that contains one nested operation. Three
logical steps produce two native calls with no cache hits. The failed
input check returns only a structured error, not partial counters.

### Find and export a pinned local formula

The installed Python SDK checks typed input/output filters, paging,
manifest mismatch, and portable export of a search result. The export
keeps only referenced definitions, rejects a changed reviewed plan hash,
and runs no atom. A separate explicit test executes the portable result
on a synthetic exact int64 without installed manifests.

### Invoke a pinned application route from an external Go module

Run `GO=/path/to/go sh scripts/smoke-go-apphost.sh` to compile the existing
pinned workbench and its two approved local packs from a temporary module.
The consumer uses the exported `apphost.Application.InvokeRoute` API and
a fixed reviewed route plan digest. It checks both signed int64 boundaries
and refusal of a stale plan digest without opening a listener.

### Optional offline FastAPI bridge

Run `sh scripts/smoke-fastapi-bridge.sh /path/to/trusted-wheelhouse` with
a compatible local wheelhouse containing FastAPI 0.166.0 and its dependency
wheels. The selected Python must already have the SDK wheel build tools
(`pip`, `setuptools`, `wheel`). The script builds this checkout's SDK in
scratch, installs into a fresh venv without an index, runs `pip check`, then
drives the synthetic ASGI check without a listener. Supply a trusted local CLI
as the second argument to skip the default same-checkout offline Go build.
It does not alter the supplied wheelhouse or add dependencies to the base gate.

### Optional registry capacity microbenchmark

Run `sh scripts/check-registry-capacity.sh [repeats]` (default five, 3–21).
It adds 1,000 and 5,000 unique synthetic identity operations to disposable
registries in memory. Each trial times registration plus snapshot, exact
lookup, compilation of one independent one-step plan per key, and execution
with exact int64 checks above 2^53. Lookup, compilation, and execution use
a fixed seed and order. The report shows batch elapsed medians and ranges,
separate from the actual stock catalog count. It is not a memory, concurrency,
or large-formula benchmark and does not count the synthetic keys as product atoms.

### Optional POSIX SDK direct-child cancellation check

Run `sh scripts/smoke-native-sdk-reap.sh` with local Go and Python wheel
build tools. The script builds the stock CLI and installs the same checkout's
SDK wheel in scratch without an index or FastAPI. It stops only the direct
child it launched, checks that cancellation and a deadline both reap it
before returning, then runs a new exact signed int64 request successfully.
This does not test cancellation during spawn, repeated cancellation during
cleanup, descendant process groups, or Windows.

### Reviewed integer tuning in the SDK

Sync and async engines expose `tune_int_literal(request, incumbent,
incumbent_sha256=..., incumbent_plan_sha256=...)`. A unique review candidate
returns exact `candidate` and `receipt` bytes plus `receipt_sha256`; ties and
no-improvement results contain only the report. The SDK writes no candidate
or receipt. If you choose to save those bytes, pass explicit files to
`verify_int_literal_tuning(receipt, incumbent, candidate, regression, fresh,
receipt_sha256=...)` for separate aggregate comparisons. The independently
reviewed receipt pins both formula files and their plans. The request and
evaluation suites are supplied local files, not independently pinned by this
command. Exact normalized overlap checks do not prove independence or
anonymity. Nothing is promoted or deployed.

`Engine.queue_job_status(directory, job, as_of=...)` and its async
equivalent project one known job without payloads. A supplied RFC3339
instant is used for exact lease/retry boundary classification, not as a
request to advance work. The SDK validates the bounded status-specific
shape; `queue_result` remains the separate successful-output API.

### Opt-in native SDK SCAN readiness

Use an already installed, trusted AtomLoom SDK wheel in a scratch Python
environment, and provide the SHA-256 of a separately reviewed native CLI.
For Windows PowerShell, for example:

```powershell
py -3 -m venv .\scan-venv
& .\scan-venv\Scripts\python.exe -I -m pip --isolated install --no-index --no-deps C:\reviewed\atomloom-sdk.whl
& .\scan-venv\Scripts\python.exe -I scripts\check-native-sdk-scan.py C:\reviewed\atomloom.exe --expect-os windows --binary-sha256 REVIEWED_SHA256
```

The script rejects an unexpected OS, binary format, or byte pin before
launching the CLI. It copies the trusted executable, text formula and input
under temporary paths containing spaces and Cyrillic, then checks the text
CLI and installed SDK portable-bundle SCAN against three exact integers
above 2^53. This is a pure local check, not a signature or release check.
A successful Mac run does not establish Windows behavior.

### Async local pure-prefix bridge

Use `await AsyncEngine.prefix_capabilities()` to check the independent
`pure-prefix-v1` profile before enabling the two host-controlled operations.
`prefix_start(store, id, formula, inputs, expect_plan=...)` records an
explicit pure JSON-formula checkpoint with revision 1 without running
it. `prefix_resume(store, id, formula, expect_plan=..., revision=...)`
advances one top-level boundary. Pass the previously reviewed plan digest
and the current recorded revision; inputs are accepted only on start.
Pending replies have no output object. A completed reply contains exact
typed outputs. Both methods return the request ID and validated checkpoint
metadata; neither retries.

This is an opt-in local Unix profile, not the generic invoke protocol or
an assistant promotion mechanism. Treat the store as private. After a
deadline, cancellation, or uncertain response, inspect
`checkpoint_status(store, id)` before deciding whether to advance.
An SDK deadline does not imply a completed commit rolled back.

The SDK bounds local caller-provided prefix JSON before encoding, then
checks the exact serialized byte length. This helper is not a public data
intake service.

### Compare a pinned validation shortlist from Python

```python
from atomloom import Engine

report = Engine("/path/to/atomloom").audit_validation_behavior(
    "contract.json", "validation.json",
    [("a.loom", reviewed_plan_a), ("b.json", reviewed_plan_b)],
    expect_cases=reviewed_validation_sha256,
)
print(report.classes)
```

`AsyncEngine` offers the same method with `await`. Pass an explicitly ordered
list or tuple of 2–8 pairs of local formula path and independently reviewed
compiled plan SHA-256. Pass the exact raw validation suite SHA-256 separately.
The SDK neither reads the input files itself nor invents pins. Stock CLI
enforces its own byte/case/step/time/allowlist bounds. A matching pin is not
authority or an identity proof.

The result is a frozen dataclass with tuples, never the raw child dictionary.
The native wire has a fixed `status: validation_behavior` discriminant, not a
version field; different or extended wire shapes fail closed rather than
being silently accepted. The receipt exposes counts, plan hashes, independent
complete-class membership, and case indexes, never examples, outputs, or
value digests. Classes are equality *on the supplied cases*, not program
equivalence. The method actually evaluates a pure fixed roster, but has no
holdout, winner, automatic promotion, network or file output.

## Optional official MCP client check

The [official MCP client checker](../examples/locked-mcp-official-client/check.mjs)
runs one reviewed pure tool over local stdio using an explicitly supplied,
already installed SDK. It preserves exact int64 from the text result with
lossless parsing and demonstrates the default structured JavaScript
Number rounding boundary. No dependency is added to the repository.
Set `ATOMLOOM_TEST_MCP_SDK` to the trusted SDK's absolute package directory
to include this optional check in the local gate.

The separate [decimal-capacity adapter formula](../examples/decimal-capacity-wire/flow.loom)
uses canonical decimal strings for every external integer and exact int64
operations internally. Both signed limits are preserved through ordinary
JavaScript `JSON.parse`. This separate example does not modify the
original numeric contract or move the existing MCP endpoint.

The [separate locked decimal MCP checker](../examples/locked-mcp-decimal-client/check.mjs)
uses that adapter with the same official SDK. Its ordinary structured
results keep both int64 limits exact as strings, without
`JSON.rawJSON` or a custom parser. The existing numeric tool's text
and structured number contracts are unchanged. Both interop tests
are optional and use only the explicitly supplied trusted local SDK.
