# Local Worker

The first Worker profile isolates pure computation in a second local process:

```sh
go run ./cmd/atomloom worker-run examples/data-quality/flow.loom.json --input examples/data-quality/input.json
```

The coordinator reads the explicitly supplied formula and input. It compiles
against the trusted standard pure catalog, then launches the **same binary**
with the fixed `invoke` command in a temporary working directory and a minimal
environment. Input goes over stdin; output is bounded JSON over stdout. There
is no shell, configurable subprocess, network listener, remote worker agent,
credential handoff or ability for a formula to select files or providers.
This one-run CLI uses an in-memory coordinator.

## Run one independently pinned portable job

`worker-run-job --sha256 JOB_SHA --expect-plan PLAN_SHA` reads one bounded
[version 1 job](../examples/queued-pure-flow/max-boundary.json) from
stdin. The input, formula and metadata travel in the same reviewed packet.
The command checks the exact byte digest before parsing, then compiles
against the stock pure catalog and requires the expected plan hash before
launching the fixed local child. A pure formula may be a standalone entry
or a portable JSON bundle with exact local definitions. It runs once, even if the older wire
field `max_attempts` is greater than one. It has neither a durable queue
nor an automatic retry or remote listener.

On success, the JSON response has `job`, `sha256`, `plan_sha256` and the
typed `outputs`. Treat both expected hashes as independent review inputs,
not as executable signatures. Do not give the command arbitrary binaries
or treat a matching plan hash as proof of native platform execution. The
[offline smoke](../examples/pinned-worker-job/smoke.py) contains two
reviewed fixtures spanning the exact signed int64 boundaries.

## Embedding with recovery

A Go host can use `process.Host.StartWorker` and `TickWorker` with its private
`atomloom.Store`. Workflow scheduling and clock ownership remain with the
host. The store freezes the formula identity and validated input at submission.
Each lease binds the task digest, a random per-task nonce and the current run
revision. A completed response must echo that binding and the compiled plan
hash and must match the declared output port types. Late, superseded, malformed
and canceled responses cannot commit; an expired lease can be reclaimed
within the attempt budget. The terminal run retains its result but drops
the staged input. Recompute is allowed for pure tasks, not for external actions.

Formula and input each have a 256 KiB limit, output has a 512 KiB limit,
and lease/attempt bounds are explicit. The stdio child uses the existing pure
protocol v1; this does not add new wire operations. If using formula libraries
in a custom host, both sides must compile against matching trusted catalog and
nested definitions. The fingerprint detects definition mismatch, not modified
handler code at the same version. Use identical trusted builds. Identity and
type validation are not independent proof of a worker's arithmetic; use known
fixtures, replay or a separately designed verification policy as necessary.
These subprocesses are not a sandbox for untrusted code. Distributed
transport, remote authentication and shared coordination are not in this slice.


## Local claim-and-complete coordinator

The separate Go package `workerqueue` lets a single local coordinator
assign trusted pure jobs to a fixed list of owner-configured node IDs.
The API is `Submit`, `Claim`, `Finish`, `Cancel` and `Get`; there is no
network transport. Use one private coordinator store and the same trusted
Go build after restarting it. A node ID is a caller assertion, not
authentication, and an approved worker is trusted to compute the reported
result. Do not expose these methods directly to untrusted callers.

A successful claim persists an attempt and expiration before returning
the formula and inputs. On expiry, another known node can take a new
attempt with a different lease. The coordinator checks the current lease,
attempt, plan and task identity before accepting typed output. Only
identical committed completions get the same receipt on retry. The
computation can repeat; successful result commit does not. The queue
retains at most 32 full job records and is not an unbounded execution service. After
restart, a queued job whose operation version is no longer available is
rejected without delaying later jobs. A mismatched stored task seal stops
the transaction instead of trusting a damaged record.

The Unix test closes and reopens the private file store with a pending
assignment, then repeats after completion to model an acknowledgement
being lost. It exercises two synthetic nodes, exact int64 output, stale
results, retry and cancellation. Run it with `go test -race ./workerqueue`.
This proves a local API, not distributed deployment, remote identity or
a shared filesystem coordinator.

For an integration check through only the public API, run
`sh scripts/smoke-worker-queue.sh` on a native macOS, Linux or FreeBSD host.
It builds a separate Go consumer and calls it in three sequential local
processes against the same private temporary store. The smoke check
verifies reclaim after expiry, exact results, stale completion refusal
and replay of a saved receipt. It is not a crash or remote worker test.

As an explicit owner operation, `PruneTerminal` can remove a batch of
terminal results and receipts at or before a specified cutoff. Queued,
running and retrying jobs stay intact. The coordinator retains a compact
retired-ID marker in the same store, so a late completion cannot attach
to a new job using the old ID. Old receipts are unavailable after pruning.
The operation is not scheduled automatically; the store reserves up to
65,536 retired IDs and refuses further pruning rather than reusing one.

Use `atomloom queue-status --dir /path/to/existing/private-store` on a
supported Unix host to see counts from one atomically published snapshot. It
does not initialize a directory, acquire the writer lock, renew leases,
or show job IDs, payloads, node IDs, or tokens. A job recorded as
running remains counted as running after its deadline until the
coordinator advances it; the command is not a liveness check. A snapshot
may be visible before the writer acknowledges directory synchronization.

For a read-only clock comparison on the same current snapshot, use:

```sh
atomloom queue-status --dir /path/to/existing/private-store --at 2026-12-20T07:10:00Z
```

The optional `leases` object reports active and expired running leases and
due and waiting retries. At the exact deadline a lease counts as expired
or a retry as due. The timestamp classifies the current snapshot; it does
not retrieve historical state, dispatch a job, or establish that a worker
is online. Omitting `--at` keeps the original counts-only response.

### Submit and execute synthetic jobs through the CLI

On supported Unix systems use a new or explicitly designated private
queue directory. Run the coordinator commands sequentially; they share
one exclusive store lock. The only accepted worker names are
`local-a` and `local-b`; they are local identifiers, not credentials.

```sh
d=$(mktemp -d)
atomloom queue-submit --dir "$d" --job examples/queued-pure-flow/max-boundary.json
atomloom queue-submit --dir "$d" --job examples/queued-pure-flow/min-boundary.json
atomloom queue-run --dir "$d" --node local-a --limit 1
atomloom queue-run --dir "$d" --node local-b --limit 1
atomloom queue-status --dir "$d"
```

An input job declares a version-1 schema, ID, exact pure formula, typed
inputs and a bounded attempt count. Its formula may be a complete
`compile-text` bundle envelope. The task identity includes the canonical
entry and every inline definition, and the isolated worker receives
that same envelope. It cannot inherit a caller's registered effects. An independently pinned `worker-run-job` also accepts a bundle and dispatches a self-contained document, while retaining the input job and compiled plan pins.
Submission validates the job before
opening or initializing the private store. Run never creates a missing
store. A command claims at most eight jobs and invokes the same installed
AtomLoom binary with the fixed local protocol; no user-provided executable,
network listener or external provider is involved. Receipts contain IDs,
attempts and statuses, not result payloads or lease tokens. This is
process separation for reviewed pure formulas, not an OS sandbox.

An owner can read a single known successful result without modifying
the store: `atomloom queue-result --dir "$d" --job max-boundary`.
It returns only that job ID, succeeded status and exact stored result.
Running or queued jobs return `temporary`; inspect queue status rather
than treating that as a request for owner approval. Unknown, pruned
or unsuccessful jobs have no readable result through this command.
A result read does not run the formula again.

### Abrupt local coordinator recovery

A Unix-only synthetic subprocess test kills a coordinator after a durable
claim returns but before completion. The replacement opens the same test
store, sees that the first claim survived, cannot reuse it before the lease
expires, then reacquires attempt two. The expired token cannot complete the
job. The second worker's exact signed-int64 result and acknowledgement survive
another reopening. This tests process death on a local private store, not power
loss, remote identity or recovery of external side effects.

## Authenticated coordinator handler for Go hosts

`workerhttp.NewHandler` exposes only `POST /v1/claim` and
`POST /v1/finish`. It never accepts remote submissions, opens a listener,
runs a formula, or adds a provider. The embedding server must require and
verify client certificates at TLS 1.3, using a private worker CA. The
handler also requires a verified leaf certificate explicitly bound to a
configured queue node ID. HTTP headers and JSON cannot choose the node.
It does not accept identity assertions from a reverse proxy.
Only expose it to trusted workers: the queue pins the lease and validates
types but cannot prove a remote computation's answer is correct.

Specify `Content-Type: application/json`, with envelope version 1.
Claim accepts only `{"version":1}`. A response indicates `empty` or gives
one assignment with its input, formula, lease expiry, attempt and
identity fields. Finish sends the job, attempt, token, plan and task
hashes, and either the output object or the failure code. Treat a lease
token as private and do not include it in access logs.
Repeated submissions of the same output object are normalized to the
same JSON bytes and return the existing receipt. Attempts to finish
under a different certificate-bound node or with changed output are
rejected. External effects stay outside this queue.

The tests use ephemeral certificates and a local test listener. A separate
worker process claims and completes one job; the next process finds the
queue empty. These tests do not deploy a coordinator or establish
cross-device operation.

An embedding worker can construct `workerhttp.NewClient` with the
approved HTTPS origin, a pinned private trust store and its own client
certificate. The client has size and time bounds and does not follow
redirects or inherit a proxy. Call `Claim`, then `workerhttp.Compute`
with the same trusted atom catalog, then `Finish`. Compute verifies the
plan identity and purity again before execution and stops at the local
observation of the lease deadline. The coordinator independently checks
expiration and binding on completion. There is no automatic retry or
cross-host clock synchronization. The Go APIs do not deploy any app.

### Try the secure Worker with the local CLI

On a supported Unix coordinator, first explicitly queue a pure job
with `queue-submit`. Provide your own test server/client certificates:
the server certificate must contain the loopback IP as an IP SAN, and
its issuing CA goes to the client. The client's issuing CA goes to the
coordinator along with the SHA-256 fingerprint of the exact client leaf
certificate in DER form. Keep private keys owner-readable only. The
CLI does not create keys or trust unrelated machine certificates.

```sh
atomloom queue-submit --dir ./pilot-state --job ./reviewed-job.json
atomloom queue-tls-serve --dir ./pilot-state --addr 127.0.0.1:7443 \
  --cert ./server.pem --key ./server-key.pem --ca ./worker-ca.pem \
  --worker-a FIRST_CLIENT_LEAF_SHA256
# In a second terminal, run once and return a receipt, not the job data:
atomloom worker-tls-once --url https://127.0.0.1:7443 \
  --cert ./client.pem --key ./client-key.pem --ca ./server-ca.pem
```

This pilot refuses non-loopback addresses on both ends. While the
coordinator has the store lock, stop it before making local queue
mutations. A separate read-only result can be retrieved with
`queue-result`. To test a real separate computer, use a reviewed
embedding deployment with mutual TLS first; this CLI intentionally does
not expose a network listener beyond loopback.

For a known exact ID, `queue-job-status --dir STORE --job ID [--at RFC3339]`
reports only its committed status, attempt counts, a bounded error code
when applicable, and its running or retry deadline. With `--at`, it labels
the lease active/expired or retry waiting/due at that instant, without
reading the clock or advancing the queue. Missing and pruned jobs are
both unavailable. It does not take the writer lock or print job data,
outputs, node IDs, or lease tokens. Use `queue-result` separately if you
intend to read a successful output.


In local Studio, open **Собрать → Редактор блоков и дополнительные инструменты → Открыть отчёт о задаче Worker**. Choose the saved compact JSON output of `queue-job-status`, not the queue state. Optionally enter its independently saved SHA-256. Studio reads at most 4 KiB in the current tab; it does not check the queue or the report's provenance or freshness. If the command used `--at`, the report contains its timing label but does not store the reference instant. A due retry or expired lease does not prove a run happened or mean it is safe to retry.

### Cancel a queued job by exact identity

An operator can retain the exact identity at admission without changing the
normal submission receipt:

```sh
atomloom queue-submit --dir "$store" --job "$job_file" --include-identity
atomloom queue-cancel --dir "$store" --job "$job_id" \
  --expect-plan "$plan_sha256" --expect-task "$task_sha256" --attempt 0
```

The first command adds `plan_sha256` and `task_sha256` to the usual receipt.
The task pin binds the exact plan, inputs, job ID and retry budget. The
attempt parameter is the current committed count (zero for `queued`; read
`queue-job-status` for a known retry). A successful cancel emits a detached
`canceled` receipt without a result. Only `queued` or `retrying` may be
canceled; even an expired `running` lease is ineligible. Read status after
an uncertain outcome rather than retrying the mutation blindly.

Cancellation and Worker claim are fenced by the store writer lock. A stale
identity, a terminal job, or losing a race never overwrites a result. Active
lease data and staged execution data are not retained on a canceled record;
previous settled receipts remain for replay semantics. This is not secure
erasure, termination of a running worker, or a network or hosted control.
Pins identify a local task and are not authorization.


### Recover the exact submission after a lost reply

Before submitting, use the same trusted binary and job file for
`atomloom queue-check-job --job JOB_FILE`. It validates the stock
submission in memory and returns `plan_sha256` and `task_sha256` only.
Retain both independently with the known job ID. This opens no queue and
does not run the formula. The task pin covers the job ID, exact compiled
plan and canonical formula/input, and retry budget.

If the response to an explicit submit is lost, read the committed
owner snapshot instead of blindly submitting again:

```sh
atomloom queue-match-job --dir "$store" --job "$job_id" \
  --expect-plan "$plan_sha256" --expect-task "$task_sha256"
```

A matching record returns only `status` and `attempt` as of that
snapshot. A different task with the same job ID and plan is a conflict.
Missing or pruned records are unavailable, and no state is initialized or
updated. Terminal records are checked using retained pins, not purged
task data. The read is not a claim, a receipt of execution, or an
authorization. It does not make submission idempotent, provide a
transaction across an event store and queue, or guarantee any external
side effect. See the [separate-process local acceptance checker](../examples/event-to-worker-audit/check.py).

### Read one pinned, committed Worker result

Retain the exact known job ID, plan SHA-256 and task SHA-256 from the reviewed
submission with the trusted local binary. In the owner’s private store:

```sh
atomloom queue-result-pinned --dir STORE --job ID \
  --expect-plan REVIEWED_PLAN_SHA256 --expect-task REVIEWED_TASK_SHA256
```

`Engine.queue_result_pinned(directory, job, expect_plan=..., expect_task=...)`
and its `AsyncEngine` equivalent expose the same boundary. The response is
`{job,status:"succeeded",attempt,result}` (a frozen Python outer receipt
with caller-owned JSON result). It intentionally includes the result data
the owner requested, not a redacted status view. Do not log sensitive
results. No plan/task digests, lease data, task inputs or formula are echoed.

The command reads one validated committed snapshot, checks exact retained
identity and returns a detached successful result. A different task under
the same plan and job ID is a conflict. Queued, running and retrying are
temporary; rejected, canceled, missing or pruned results are unavailable.
Nothing is initialized, written, rerun, retried or sent to a listener. This
is a private Unix-store read (darwin/linux/freebsd), not a Windows or remote
store client. A match is not an authorization, live lease, execution
attestation, external-effect guarantee or recovery of purged task inputs.
The older identity and result commands work independently as before.

## Recover a completed local maintenance plan

The [recurring maintenance Worker checker](../examples/recurring-maintenance-worker/check.py)
uses the editable planning formula as a pinned local queue submission. It
discards one completed Worker's response on purpose, then recovers the exact
stored result from a fresh process. Removing a holiday changes the task
identity and cannot reuse the closed job ID. This is an offline demonstration
of recovery after a missing reply, not a guarantee about external effects.

## Verify the Windows capability boundary

The standalone Windows boundary checker is not present in this checkout. The
[compiled feature-report test](../cmd/atomloom/local_features_test.go) checks
which local capabilities are included for its build OS, and the
[queue backend for unsupported build OSes](../cmd/atomloom/queue_run_other.go) returns unavailable
for persistent submit/run stores. The portable [maximum](../examples/queued-pure-flow/max-boundary.json) and
[minimum](../examples/queued-pure-flow/min-boundary.json) integer job fixtures can
be inspected independently. Neither these fixtures, the build report nor a
Windows cross-build establishes support for a persistent Windows Worker;
a native platform acceptance run remains separate.
