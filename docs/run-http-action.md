# Read, conditionally submit, and verify

Use `run-http-action` for a workflow that reads one HTTPS service, may
submit **one JSON object**, and reads the service again to check the result.
The command is opt-in. The regular runner and the two GET-only commands
cannot submit this action.

## Try a complete offline run

Save these four files together. This example finishes a pending job. It
considers the job complete only if a separate status read returns `done`.

**job.loom**

```text
loom 1;
formula finish_job;
input status_url: string;
input finish_url: string;
input payload: object;
let before = http.get@1.0.0(url = $inputs.status_url);
let ready = logic.equal_string@1.0.0(a = $steps.before, b = "pending");
let finish = http.post_json_if@1.0.0(url = $inputs.finish_url, body = $inputs.payload, enabled = $steps.ready);
let after = http.get@1.0.0(url = $inputs.status_url) after finish;
let check = logic.equal_string@1.0.0(a = $steps.after, b = "done");
output verified = $steps.check;
```

**input.json**

```json
{
  "status_url": "https://example.invalid/jobs/7",
  "finish_url": "https://example.invalid/jobs/7/finish",
  "payload": {"state":"done"}
}
```

**manifest.json**

```json
{
  "schema": 1,
  "gets": [
    {"step":"before","url":"https://example.invalid/jobs/7"},
    {"step":"after","url":"https://example.invalid/jobs/7"}
  ],
  "post": {
    "step": "finish",
    "url": "https://example.invalid/jobs/7/finish",
    "body": {"state":"done"}
  }
}
```

**replies.json**

```json
{
  "schema": 1,
  "replies": [
    {"step":"before","body":"pending"},
    {"step":"after","body":"done"}
  ]
}
```

```sh
atomloom run-http-action job.loom --input input.json \
  --allow-action manifest.json --replay replies.json
```

Replay performs no network calls or DNS lookups. It accepts only the GET
bodies in manifest order, with the same [reply format](run-http-sequence.md)
as `run-http-sequence`. It rejects live flags and uses no persistent store.

Both modes return one JSON object with `outputs`, `plan_sha256`, `steps` and
`delivery`. The example returns `outputs.verified=true`, `delivery="simulated"`
and the steps `before`, `ready`, `finish`, `after`, `check` in order.
Change the first reply to `done` to see `skipped`. Change the last reply to
`pending` to see `verified=false`.

## Authorize a live run

1. Choose a trusted HTTPS service and review the operation, the input and
   the exact manifest independently. A permission may reach private hosts.
   Check every URL, query, path escape and field in the submitted object.
2. Review the formula, especially the conditions for `enabled` and `verified`.
   Replay the reviewed files with synthetic responses. Save the full
   `plan_sha256` in a trusted location. A plan hash pins the compiled logic.
   The caller still controls the input and the permissions.
3. Choose a stable operation ID and a trusted, private store path on durable
   local storage. Keep the same ID and path for every recovery attempt.
   On the first run supply a **new** directory path under an existing parent.
   The CLI creates the directory with mode 0700. An existing directory must
   already contain a complete AtomLoom store with its lock and state files.
   Live file stores are available on Linux, macOS and FreeBSD.
4. Provide the reviewed hash explicitly. The command never chooses a live
   pin or operation ID for you. In this example the caller sets `REVIEWED_HASH`
   to the previously saved value and runs the command on the reviewed files.

```sh
atomloom run-http-action job.loom --input input.json \
  --allow-action manifest.json --store ./job-ledger \
  --operation job-7-finish-v1 --plan-hash "$REVIEWED_HASH"
```

For authentication, append `--bearer-stdin` and pipe a short-lived token
from a trusted secret provider. The token applies to every approved
request. The CLI rejects interactive token entry. Keep credentials out of
arguments, URLs, inputs, formulas and replay files. See [run-http](run-http.md)
for token syntax.

The operation ID accepts 1–128 ASCII letters, digits and `.`, `_`, `:`, `-`.
The plan hash is 64 lowercase hexadecimal digits. The manifest limit is
128 KiB. It permits 2–8 ordered GETs and one conditional POST on the same
HTTPS authority. All GETs except the last must precede the POST. Use data
references or explicit `after` dependencies to enforce that order. The final
GET must depend on the POST and feed the boolean output `verified` through
data references. Runtime arguments must match the approved URLs and JSON
object. A mismatch can stop a run after earlier requests have already run.

## Interpret the result and recover

| `delivery` | What the runner knows |
| --- | --- |
| `simulated` | Replay reached an enabled POST without sending it. |
| `skipped` | The first execution evaluated `enabled` to false. |
| `attempted` | The runner received an HTTP response to the POST, including a possible error status. |
| `unknown` | The runner cannot establish whether the server received the POST. |

A zero exit code means the formula completed. **Check `outputs.verified`**
before treating a live operation as successful. Review the actual predicate
in the pinned formula. A dependency on the final GET alone cannot prove that
the predicate checks the right state. Replay verifies only the supplied data.

The store reserves an operation before the first request. If a process stops,
a response disappears or verification fails, repeat the same command with
the same files, store and operation ID. It can read the service again and
recompute `verified`. It cannot submit a second POST under that reservation,
even if the first attempt stopped before sending. Changing the source bytes,
inputs or permissions while reusing the ID can produce a conflict.

A missing or damaged ledger invalidates the protection against repeat
submissions. Preserve the directory and its history. If you lose it, inspect
the remote state independently before authorizing any new operation. A new
ID or store authorizes a separate attempt. The runner cannot guarantee
exactly-once processing by a remote service.
