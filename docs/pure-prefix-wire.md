# Pure prefix continuation over a local CLI

`atomloom invoke-prefix` is a separate opt-in profile. It does not add
operations or states to [`atomloom invoke`](protocol.md). Discover support
explicitly with:

```sh
atomloom invoke-prefix --capabilities
```

The supported profile reports exactly:

```json
{"profile":"pure-prefix-v1","protocol":1,"operations":["start","resume"]}
```

The command requires the native private file store (macOS, Linux or FreeBSD).
An embedding host supplies a trusted store directory, a run ID, an independently
reviewed lowercase 64-hex plan pin, and the expected revision in argv:

```text
atomloom invoke-prefix --store DIRECTORY --id RUN_ID --expect-plan SHA256 --expect-revision N
```

The host owns the directory, credentials, run ID and plan selection. Do not
accept these flags, raw checkpoint data or any filesystem choices from a
request body or a formula. The JSON request is a single strict UTF-8 object
of at most 1 MiB. Its exact fields are `profile`, `protocol`, `request_id`
(ASCII alphanumeric first, then alphanumeric or `._-`, at most 96 bytes),
`op` and `payload`. Profile and protocol must match capability discovery.

- Revision **0**, `op:"start"`, payload `{formula,inputs}`: compile the flat
  schema-1 JSON formula, verify its pure profile and expected plan, validate
  the typed input and create revision 1. This does not execute an atom.
- Positive revision, `op:"resume"`, payload `{formula}`: verify the same
  pure plan and the current revision, then commit at most one previously
  uncommitted top-level step. This is a bounded continuation, not a timer or
  event subscription. A zero-step formula still needs one resume to commit
  its final output.

The exact successful response has `profile`, `protocol`, `request_id`,
`status` and `checkpoint`. The detached checkpoint contains `id`,
`plan_sha256`, `revision`, `completed`, `total` and `done`. Waiting responses
contain only that metadata; completed responses include an additional
`outputs` object. Errors use the normal nonzero CLI exit and sanitized
stderr; error responses never contain checkpoint payloads or outputs.

The fixed limits are 128 top-level steps, 256 KiB normalized input, a 1,024-step
logical budget, 512 KiB charged output budget, one retry-budget unit and a
1,000 ms deadline per resume. The store persists typed inputs and intermediate
values; protect it as data, not as a portable authority token. Profile
provenance is recorded in the same transaction as start and generic checkpoint
runs cannot be resumed through this wire. For a run created here, use the
existing read-only `checkpoint-status` / `checkpoint-result` commands for
reconciliation, not generic write/advance commands.

This profile accepts no external effects, approval handoffs, `action_required`
states or user-provided checkpoint blobs. Only one revision can commit;
concurrent or interrupted calls can duplicate **uncommitted pure work**.
A canceled caller or lost reply does not establish whether a transaction
committed; reconcile through the read-only commands and do not retry blindly.
Plan identity alone is not runtime-version attestation; use a deliberately
reviewed local executable.
