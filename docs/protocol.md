# Protocol 1: bounded local JSON

Run `atomloom invoke`. The command accepts exactly one UTF-8 JSON object
on stdin (maximum 4 MiB including framing). It writes one JSON object to
stdout or returns a nonzero transport exit with sanitized stderr.
A formula rejection is an in-band `state: "failed"` response and exits 0.
Validate the exact `protocol`, `request_id`, `state` and operation-specific result.

```json
{"protocol":1,"request_id":"demo-1","op":"run","payload":{"formula":{"schema":1,"name":"echo","inputs":{"name":"string"},"steps":[],"outputs":{"value":{"ref":"inputs.name"}}},"inputs":{"name":"Ada"}}}
```

- `capabilities`: empty payload; returns build, supported schema/protocol
  versions, active exact-version atoms and operations.
- `validate`: formula and optionally inputs, no execution.
- `explain`: formula and optionally inputs, no execution, returns plan and hash.
- `contract`: formula only. Returns the same versioned input and output schemas
  as the CLI and matching inner/outer plan hashes. Rejects input data and trace
  requests rather than starting a run.
- `run`: formula and inputs, returns outputs and plan hash. An optional
  `expect_plan` must be a lowercase 64-digit hexadecimal plan hash. The
  native adapter rejects a mismatch with `invalid_version` before dispatch.
  This binds plan identity, not input values or execution authority. Older
  adapters that do not recognize this field reject the request. Optionally add
  `"trace":"top_level"` to the payload to include a runtime completion trace
  in the same response. Requests without it retain the original response shape.
- The current protocol implements a **pure profile**. It never accepts a
  raw checkpoint, runtime path, model credentials, permission claims or
  arbitrary provider descriptors. Continuation states (`waiting`,
  `action_required`) and `resume` are not implemented in this profile; the
  existing embedding APIs must handle durable approvals.

For example, a traced run can add:

```json
{"trace":{"scope":"top_level","steps":[{"id":"compute","output_kind":"int64","state":"completed"}]}}
```

The trace records top-level logical step completions in execution order,
including completed controls or cache-hit steps. It does not record values,
timings, retry attempts, branch choices, or individual native dispatches.
A runtime failure reports only the completed prefix and the usual structured
error, with no outputs. Rejections before execution have no trace. A valid
run with no completed steps has an empty `steps` array. The whole reply still
fits the protocol response limit or returns the existing `limit` error.

The [Python client](../python/README.md) invokes a trusted local executable,
with a private temporary working directory and minimal environment. Stdout
and stderr are drained concurrently and bounded. Cancellation, queue deadlines,
invalid responses and nonzero exit codes are distinct from formula rejection.
A subprocess alone is not a sandbox for untrusted code; register trusted atoms.
