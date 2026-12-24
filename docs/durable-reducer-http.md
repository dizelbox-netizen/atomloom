# Local bearer-authenticated durable reducer

The explicit foreground command serves the [durable request reducer](durable-reducer.md)
over one owner-controlled HTTP entry. It is separate from existing stateless
`serve`, the job dashboard, WATCH, event wait and Worker. The formula is still
a reviewed pure entry compiled against the stock standard registry. It cannot
select an external provider, acquire credentials, run arbitrary programs or
perform external writes.

For visual authoring and exact manual launch file preparation, see
[Studio durable application](studio-durable-reducer.md). Studio does not
start this process.

## Start a local instance

Use exactly one private Store directory and the reviewed initial JSON and plan
hashes. Create a separate owner-private token file, mode 0400 or 0600, with one
cryptographically random 32-byte secret encoded as 64 lowercase hexadecimal
characters (one trailing LF is permitted). For example, use a new private
directory and `(umask 077; set -C; openssl rand -hex 32 > owner-private-token)`.
Do not pass the token value in command arguments or expose it in logs. The
server rejects symbolic links, multiple hard links, non-regular, wrong-owner
and files whose Unix mode grants group/other access. The containing
directories and OS account remain trusted; these mode, owner and link
checks are not a general ACL audit or defense against another process
with root or otherwise authorized file access. The token is loaded once
at startup, hashed in memory and never returned. Its format alone does not prove entropy.

The example [editable counter](../examples/durable-reducer-counter/) has the
exact inputs `state: object, request: object` and outputs `state: object, result: int64`.

```sh
atomloom app-serve-reducer examples/durable-reducer-counter/flow.loom \
  --store ./private-reducer-store \
  --initial examples/durable-reducer-counter/initial.json \
  --expect-plan "$PLAN_SHA256" --expect-initial "$INITIAL_SHA256" \
  --max-receipts 16 --token-file ./owner-private-token --addr 127.0.0.1:0
```

The two pins must come from the independently reviewed compiled plan and the
exact initial file bytes. Startup verifies both before touching the selected
file Store; a foreign or incompatible initialized Store is not adopted.
Only numeric IPv4 `127.0.0.1` is allowed, with a reviewed fixed port or port
zero to request an ephemeral one. The single startup line is
`{"address":"127.0.0.1:PORT"}` with the bound numeric port, not an authentication
receipt or readiness guarantee. The current FileStore profile supports
macOS, Linux and FreeBSD; unsupported platforms fail without binding.

## Explicit native client request

The only application route is `POST /api/apply` at that exact numeric
authority. Send exactly one `Authorization: Bearer ...` header with the
owner-supplied token, exactly one valid `Idempotency-Key`, and a JSON
object with `Content-Type: application/json` (optional UTF-8 charset).
The token is checked before the application handler reads the request body
or enters the Store. The HTTP transport may nevertheless receive or drain
bytes of a refused request.
Request bytes are bounded; compressed bodies, trailers, query strings,
unrecognized media parameters, and aliases of the route are refused.

For example, a local native Python client can read the same private token file
without putting its value in a process argument. Substitute the announced
numeric port and use the exact request fixture bytes:

```python
import http.client
from pathlib import Path

secret = Path("owner-private-token").read_bytes()
if secret.endswith(b"\n"):
    secret = secret[:-1]
body = Path("examples/durable-reducer-counter/request-first.json").read_bytes()
c = http.client.HTTPConnection("127.0.0.1", PORT, timeout=8)
try:
    c.request("POST", "/api/apply", body=body, headers={
        "Authorization": "Bearer " + secret.decode("ascii"),
        "Idempotency-Key": "first",
        "Content-Type": "application/json",
    })
    response = c.getresponse()
    if response.status != 200:
        raise RuntimeError(f"request refused: HTTP {response.status}")
    print(response.read(256 * 1024).decode("utf-8"))
finally:
    c.close()
```

After initial zero, the first fixture returns exact result 2. Sending the
second fixture under a new ID returns 5. Repeating the first ID with the
exact original body returns its original typed receipt (result 2), without
another plan dispatch or Store revision. Reusing a committed ID with other
valid bytes conflicts. After a lost response, reopen the same Store with
the same reviewed plan and initial pin and retry the exact original ID and
body. This resolves a committed state change, not an exactly-once computation
or external action. Cancellation and failure before the reducer's last
context check abort; the Store may still commit after that check or report
an ambiguous storage result. A client timeout is not proof of rollback.

## Security and lifecycle boundary

The numeric listener authority is enforced by the existing loopback server
and the reducer handler. This profile is deliberately **native-client only**:
any Origin (including a same-origin, empty or duplicate header), browser
Fetch Metadata or Cookie is refused. There is no CORS access, preflight
handler, ambient cookie authentication, state GET, status route, token
printing or automatic request dispatch. The receipt envelope does not
automatically reveal the state, request or token; the reviewed pure formula
controls its explicit result and could deliberately echo state or request
fields. Review that confidentiality boundary before use. There is no
TLS or public deployment profile: other local clients with the bearer can submit requests, and a
process with sufficient OS privileges can read local memory or files.
Keep the bearer private and never expose this handler through a public
proxy or listener. Stop the foreground instance and restart explicitly to
load a new owner token; the token does not change the durable plan binding.

The handler limits concurrent accepted requests, headers, body and plan
execution through its fixed local profile. Storage locking and publication
are not context-interruptible; response timeout does not guarantee rollback.
No account login, real external action, remote endpoint or provider is
created by this example. The synthetic process test discards the first
HTTP response, terminates its owned local server, restarts from the private
Store, verifies the exact replay and successor state, then shuts down the
owned replacement normally. The core FileStore
test separately models process exit after a durable commit but before the
core method can deliver the reply.

For an isolated check through a separately built stock CLI, the fixture includes
[check-http.py](../examples/durable-reducer-counter/check-http.py). Pass the
reviewed binary path and its independently obtained SHA-256. The checker uses
only its own temporary private Store, owned 127.0.0.1 processes and synthetic
requests; it never attaches to an existing server or Store.
