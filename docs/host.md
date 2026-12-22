# Host responsibilities

## Trust and authorization

Load only trusted implementations into a registry. A pure handler runs as
ordinary Go code with process privileges. Treat inputs, proposed formulas,
HTML and model output as untrusted data. Check the destination, authenticated
identity and resource state independently. Never feed untrusted instructions
to a shell or grant a formula the ability to approve itself.

Compilation accepts pure operations by default. For a read, write or external
effect the host must allow that class in `Compiler.Allow` and supply a `Guard`
at execution. Build `Identity` from the authenticated caller. Scope `Operation`
to a unique business command and reuse it on redelivery. `Describe` binds
the normalized arguments to resource, recipient, organization, amount and
resource revision. Use `Intersect` over independent platform, user, task,
role and formula policies. Denial wins. A matching, unexpired `Rule` can
implement a narrowly scoped automatic decision. Check revocation on every
call, including immediately before dispatch.

`Plan.Explain` invokes no handlers. A non-nil `Limits.Simulate` map replaces
every effect with a versioned synthetic handler and requires an
`OnSimulation` observer. Missing replacements are denied. Keep simulation
results and checkpoints separate from live runs.

For `Ask`, capture the request ID through `Guard.Notify`. On an authenticated
owner endpoint, verify the displayed terms and call `Approve(store, id, until)`.
Resume the same plan, identity, inputs and business operation. A grant is
consumed once. A changed request needs a fresh decision. Provide a separate
guard per run. See [the approval tests](../effect_test.go).

## Writes and unknown outcomes

A write or external action uses the host's versioned `Provider`. The guard
reserves the budget and records an intent transactionally before calling
`Apply`. It keys the operation by host, subject, business operation and step
path. Mapped steps include a digest of the stable item ID. A changed request
on the same key conflicts. Budget buckets are cumulative per host, subject
and currency within a store. The host owns the budget period and resets.

A lost response, an unconfirmed acceptance or a crash after durable intent
requires `Lookup` against the same provider key. Confirmed output is stored
and reused. An unresolved lookup returns `unknown_outcome`. This also covers
a crash between recording intent and reaching the provider. Stop and
reconcile in the provider's authoritative ledger before any new command.
Keep the reservation until a trusted reconciliation procedure resolves it.
Cancellation cannot undo a committed action. A compensating action needs
its own policy, identity and grant. No cross-system exactly-once guarantee
is possible.

## Persistence and scheduling

`Memory` is for one process lifetime. `OpenFileStore` is available on macOS,
Linux and FreeBSD. Use a trusted 0700 directory on a local filesystem and
one owner. The store uses a process lock, checksummed format 1, private
temporary files, fsync and atomic rename. The 64 MiB snapshot is rewritten
on each transaction. Back up the closed store before upgrades. The checksum
detects accidental corruption. Host access controls must prevent tampering.
The store contains business data in plaintext. Protect backups and enforce
retention separately. For larger jobs implement the transactional `Store`
interface. Callbacks must avoid reentering the same store.

A `Checkpoint` holds a trusted prefix of completed top-level steps and
consumed budgets. Keep it private. It binds the plan, inputs, execution mode
and identity. Persist it at a safe boundary after execution returns. Resume
with the same bindings and recheck authority. A partially completed map can
restart from its beginning. Use `process.Host` for page-level recovery.

1. Call `Host.Start` with a stable run ID, plan, total items and tick budget.
2. At each wake-up, call `Tick` with the current revision and a source that
   replays the same page at the same offset and cursor. A transaction fences
   competing workers. Supply a durable guard for mutations.
3. Success advances the offset and stores the page result. A crash before
   that transaction replays the page once its lease expires. The action
   ledger reconciles previously dispatched writes. A changed plan is rejected.
4. Use `Wait` for a due time or deadline. Wake a waiting run with `Control`
   after an event. Approval, reconciliation and pause hold no worker. Resume
   explicitly. Success, rejection and cancellation are terminal. Inspect
   saved pages for partial progress.

For a plan with a write or external action, the first claim pins the guard's
subject, host and business operation to the logical run and plan. A simulation
cannot resume a live run or become one. Each retry must supply the same
identity and durable action ledger, and the host must still verify the caller
and current policy. The binding prevents accidental changes of provider keys.
It does not authenticate a caller or restore a lost ledger.

Older saved runs remain readable. A pure run or a write plan that has never
started can continue after an upgrade. A previously attempted write plan
without a saved binding returns `conflict` before reading the next page.
Reconcile its ledger with the provider before authorizing any replacement.

[The restart test](../process/mapped_effect_restart_unix_test.go) stops a
local process inside a mapped page after its second provider commit. Pure
checks on the unfinished page can run again within the tick budget. The
confirmed item reuses its receipt. The uncertain item blocks later writes
until lookup confirms it. The last invalid item returns a per-item error.

`Accept` and `Poll` commit message identity, handler state and cursor together.
Use the callback only for transactional changes. Return late or future
messages to a host-defined review channel. `Watch` keeps the last successful
baseline during outages. Persist its fields between observations. `Admit`,
`NextInterval` and `NextDaily` help the host enforce overlap, catch-up and
time zone policy. A skipped local minute is skipped for that date. A repeated
minute can occur twice. Deduplicate by local date when that is the intended
business rule. The library starts no background scheduler.

## Fixed HTTPS read endpoints

`connectors.JSONEndpoint` registers one host-chosen HTTPS GET address as a
versioned `Read` atom. The formula cannot substitute a URL, add a query,
change the method, supply headers or follow redirects. The host puts the
returned `Terms.Resource` into the guard's resource check, then authorizes
that exact atom and resource. Reject undeclared destinations in the host
policy; a trusted custom transport may apply local credentials and TLS
settings. Requests are bounded and accept typed JSON only. The command-line
HTTP app runner does not allow this non-pure operation.
