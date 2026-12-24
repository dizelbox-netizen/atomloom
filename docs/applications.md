# Formula applications

An application is a self-contained JSON document. Exact-version formulas form
a reusable operation catalog. Any formula can call another named formula
by version; the compiler checks types, detects cycles, and hashes the plan
including its transitive formula dependencies. A single stored formula can
power an API route, a real HTML screen and, via a Go embedding, another process.

## Run the sample

```sh
go run ./cmd/atomloom check-pack examples/local-dashboard/status.pack.json
go run ./cmd/atomloom check-app examples/local-dashboard/app.json --pack examples/local-dashboard/status.pack.json
go run ./cmd/atomloom serve examples/local-dashboard/app.json --pack examples/local-dashboard/status.pack.json --addr 127.0.0.1:7070
```

Open http://127.0.0.1:7070/ or call the API:

```sh
curl -fsS http://127.0.0.1:7070/healthz
curl -fsS -H 'Content-Type: application/json' http://127.0.0.1:7070/api/report \
  --data '{"csv":"ticket,status,owner\nA-01,open,Ada\nA-02,done,Lin\n","status":"open"}'
```

The report returns an object with one matching row and `"count":1`. No database,
models, network credentials, JavaScript or external service are needed.
The same CSV filter drives both the dashboard and the JSON API.

## Contract

- `schema: 1`; `name` is the application identifier.
- `operations` is an object keyed by exact versions, e.g. `team.normalise@1.0.0`.
  Each value is a complete typed [formula](formulas.md) with its usual version.
- Each route declares `method`, exact `path`, `use`, `format`, and `output`.
  `GET` accepts exact typed scalar query fields; `POST` accepts a JSON object
  with the formula's declared inputs, with no query string.
- `format` is `json`, `text`, or `html`. The last two require a string output.
  Use `render.table_page@1.0.0` for an HTML table with escaped data and title.
- Startup validates every operation and route. `check-app` returns exact
  operations, plan hashes and input shapes without starting a server.
  The Go `apphost.Compile` API accepts a trusted registry snapshot and
  returns a conventional `http.Handler`.

## Boundaries

The built-in CLI server is local to the machine, not a public deployment
profile. It accepts numeric loopback addresses and checks the Host header.
It limits request size, execution time, steps, response size and simultaneous
requests. HTML is sandboxed and has no script or remote resource access.
The bundled app runner allows only pure atoms; there is no path from a JSON
manifest to an OS command, file write, outgoing request or credentials.
A Go host can register additional trusted pure atoms. Side effects for real
work must continue to use the existing [host and guard APIs](host.md) with
explicit capability, provider and authorization configuration. Do not mount
the sample handler on a public interface without your own authentication and
resource controls.

## Catalog growth

Publish reusable, versioned operation packs rather than copying formulas.
Use small pure primitives for data movement and typed transformations,
versioned composites for the business logic, and providers for effects.
Use `packs.Library` from Go to install a bundle atomically and obtain a compiler
snapshot, or repeat `--pack` in the CLI in dependency order. Bundles use exact
operation versions and cannot override native atoms or other definitions.
The local runner never downloads packages or resolves floating versions.
Registry distribution, lockfiles, capability-specific application hosting
and durable application supervision are follow-on work.

### Run a formula with a pinned local pack

Use `--pack FILE SHA256` after the formula path with `compile-text`,
`run-text`, `validate`, `explain` or `run`. Repeat the flag in dependency
order, dependencies first, up to 32 packs per command. Use the full lowercase
digest from a trusted source (or calculate it from an audited local fixture).
The CLI reads bounded regular files and installs the exact pinned bytes into
a temporary in-memory library. It does not search the working directory for
packs or resolve a floating version. Pack use is explicit for every command.

The source file and the loaded packs both contribute to the resolved plan.
When compiling text and then running the canonical JSON, supply the same
pack arguments both times. A missing or changed package stops the command
before any formula step executes. Using a pack does not allow effects.
The versioned `invoke` protocol does not accept pack paths. Both Python
clients support [explicit pinned packs](../python/README.md#pinned-formula-packs)
through the separate bounded local CLI file commands.

This bundled example maps a pure field lookup over two records. The second
pack depends on the first, and the output retains source order and exact
signed integers. These two pins apply to the checked-in synthetic files:

```sh
p=examples/pinned-map
a=63bb081c796227b39fcda254a9918b53a86e1eeb3866224970a30c5eb817af7e
b=9d88e9c3162549f85ecc313186bf43fb470e5d6ab8f1a621bb44defd232f77fd
go run ./cmd/atomloom run-text "$p/flow.loom" --input "$p/input.json" \
  --pack "$p/lookup.pack.json" "$a" --pack "$p/mapper.pack.json" "$b"
go run ./cmd/atomloom run "$p/flow.loom.json" --input "$p/input.json" \
  --pack "$p/lookup.pack.json" "$a" --pack "$p/mapper.pack.json" "$b"
```

Both commands return `expected.json`. The unit of reuse here is a composed
operation, not a new native atom.

### Offline Hub

Use the Hub to discover and run operations from local, explicitly pinned
bundles. Each `--pack FILE SHA256` supplies a full lowercase SHA-256 digest
of the exact file bytes. Repeat the option in dependency order. A mismatched
digest stops the command before any formula runs, even if only whitespace
changed. A digest verifies integrity against a pin you already trust; it does
not authenticate the publisher or make an untrusted pack trustworthy.

```sh
pack=examples/local-dashboard/status.pack.json
pin=$(shasum -a 256 "$pack" | cut -d' ' -f1) # trusted bundled example only
atomloom hub-search --pack "$pack" "$pin" --query filter --id demo.status@1.0.0 --version 1.0.0
input=$(mktemp)
printf '%s\n' '{"csv":"id,status\nA,open\nB,closed\n","status":"open"}' > "$input"
atomloom hub-run demo.status.filter@1.0.0 --pack "$pack" "$pin" --input "$input"
rm "$input"
```

Search returns matches sorted by operation key, with the compiled plan hash
and the source manifest digest. Filters combine by intersection: `--query`
matches a case-insensitive substring of the operation key, `--id` matches
the exact pack ID, and `--version` matches the exact operation version.

`hub-search-typed` adds optional named input and output subsets. It
returns complete port maps and pins, but does not execute a formula.

```sh
atomloom hub-search-typed --pack "$pack" "$pin" \
  --input-port csv:string --output-port rows:records --limit 20
```

Use all required filters together. Additional ports on a result are
allowed, so inspect the returned signature before supplying inputs.
Pass the returned `next` to `--after` with the same filters and ordered
pack pins to read the next page. This checks type compatibility only,
not the formula's business meaning.

No match is `[]`; several matches are listed, never resolved implicitly.
Run accepts only an exact versioned operation key, with an optional JSON
input object (default `{}`). It returns the formula's output object. There is
no global install, daemon, network registry, or saved state between commands.

A Hub command accepts at most 32 pack arguments, up to 1 MiB per
manifest, and up to 4 MiB for the run input. Use regular files in directories
you control; the CLI rejects symbolic links at the final path component and
special files. On macOS, Linux, and FreeBSD it also opens nonblocking and refuses final-component
symlinks at open time to protect against common file-replacement races.

### Rank only qualifying local candidates for review

Typed Hub search matches requested port subsets. Before ranking candidates
for a fixed goal, a host may also require exact input and output types,
reviewed version and manifest/plan pins, and a pure no-capability plan.
See the [offline shortlist checker](../examples/hub-qualified-tag-rank/check.go):
a better tag match cannot allow an incompatible, unreviewed, or effectful
candidate into the shortlist. Only the separate ranking formula executes.
A shortlist is metadata for review, not an approval to run a candidate.

### Plan dependencies without installing

```sh
p=examples/pinned-map
a=63bb081c796227b39fcda254a9918b53a86e1eeb3866224970a30c5eb817af7e
b=9d88e9c3162549f85ecc313186bf43fb470e5d6ab8f1a621bb44defd232f77fd
atomloom hub-plan --pack "$p/mapper.pack.json" "$b" --pack "$p/lookup.pack.json" "$a"
```

Unlike formula execution, the planning command accepts manifests in any
order and returns a deterministic dependency-first list if `ready` is
true. A well-formed but incompatible set returns `ready: false` with
structured issues: missing exact versions, disallowed atom declarations,
cycles or unsuccessful compilation. Check `ready`, not just the process
exit code. Resolution issues name the operation and required version;
a compilation issue names the failing pack and error code, not a port.
A wrong pin or malformed manifest fails without a plan. The
command does not search for dependencies, execute formulas, or install
packs into a user environment. It sees only the supplied local files.

### Manifest-only operational board

```sh
atomloom serve examples/operational-board/app.json --addr 127.0.0.1:7070
```

Open `/` for an HTML table or `/api/metrics` for the same grouped
records as JSON. The checked-in rows are synthetic and entirely inside
the manifest. The HTML escapes text that looks like markup; both routes
retain the full maximum int64 value. This example does not contact any
service or require a database, and it binds only to numeric loopback.

### Read the assigned address for a locked local server

For a caller-owned loopback test, opt in to one startup JSON line:

```sh
atomloom serve app.json --lock app.lock.json --addr 127.0.0.1:0 --announce-address
# {"address":"127.0.0.1:51944"}
```

The operating system selects the port. The exact lock comparison and bind
must pass before the line is written. This announces the numeric local
socket only; it is not a health check, authorization, or proof of the
lock's provenance. A failed write closes the listener without serving.
Other commands and the usual `serve` output are unchanged.

## Verify pinned composition and replay its handler

Use dependency-first `--pinned-pack FILE SHA256` on `check-app` or
`serve` to link exact local manifest bytes. The original `--pack FILE`
remains available for trusted development, but a single command cannot
mix pinned and unpinned modes. The CLI does not fetch dependencies.
Wrong bytes, wrong pins and unavailable exact versions fail before serving.

```sh
p=examples/pinned-map
app=examples/pinned-workbench
a=63bb081c796227b39fcda254a9918b53a86e1eeb3866224970a30c5eb817af7e
b=9d88e9c3162549f85ecc313186bf43fb470e5d6ab8f1a621bb44defd232f77fd
atomloom check-app "$app/app.json" --pinned-pack "$p/lookup.pack.json" "$a" --pinned-pack "$p/mapper.pack.json" "$b"
atomloom replay-app "$app/app.json" "$app/replay.json" --pinned-pack "$p/lookup.pack.json" "$a" --pinned-pack "$p/mapper.pack.json" "$b"
```

Replay drives the same pure HTTP handler without binding a listener.
A version-1 suite contains up to 32 synthetic GET or POST cases with a
local relative request target, input (an object for POST or null for
GET), expected HTTP status, format and expected value. JSON comparisons
preserve exact int64 values; text and HTML comparison is exact text.
The report contains only `passed`, `cases`, and 1-based `mismatches`,
not request or response bodies. A valid suite with mismatches returns
a report with `passed: false`. Replay does not exercise network host
checks, deploy the app, or authorize a candidate.

For an explicit preflight on a reviewed app, save
`atomloom app-lock MANIFEST [--pinned-pack FILE SHA256 ...]` to a new
local file. It records the exact manifest digest, ordered package pins,
and route/operation plan hashes, without starting the app. Use
`atomloom verify-app-lock MANIFEST --lock FILE [same pins]` to compare.
For exact pre-pinned local bytes, put `--expect-manifest SHA256` immediately
after the manifest when creating the lock. During verification use
`verify-app-lock MANIFEST --lock FILE --expect-manifest MANIFEST_SHA256 --expect-lock LOCK_SHA256`,
then append any ordered pack pins. The explicit verification form requires
both byte pins. A stale pin is refused before compiling the manifest or
loading packs; each raw file is checked before its own contents are decoded.
A matching pin is byte identity, not approval or authenticity.
A valid comparison with changes returns `status: changed` and the
categories changed; CI must require `status: unchanged`, not just exit 0.
Add `--lock FILE` immediately after the replay suite path to refuse
replay if the rebuilt application differs. A lock does not sign the
source, authorize it, or prove that native registered Go handlers
have identical machine code.

The release tests relocate identical app and pack bytes to independent
directories and still get the same lock. A native descriptor change under
the same operation key changes the dependent route and operation plan
hashes; a handler implementation change with identical declarations does
not. Neither comparison dispatches a handler.

For a reviewed **local** service, the same lock can also gate startup:

```sh
atomloom serve "$app/app.json" --lock approved-local.json --addr 127.0.0.1:7070 \
  --pinned-pack "$p/lookup.pack.json" "$a" --pinned-pack "$p/mapper.pack.json" "$b"
```

A mismatch returns `conflict` before opening a listener. A match serves
the same compiled application that was checked; it does not reread the
manifest to start the service. The flag is optional and cannot be combined
with legacy unpinned packs. It does not replace authentication or the
built-in numeric loopback restriction. To exercise the built CLI on a
temporary numeric loopback port, use `scripts/smoke-locked-loopback.py`
with an absolute path to the built CLI, followed by
`examples/pinned-workbench examples/pinned-map`.

### Run a prepared local Hub set in dependency order

`hub-run --resolve-order` accepts explicit pinned manifests in any order.
For example, list the mapper before its lookup pack from the pinned-map
fixture, then request the exact `local.mapper.item@1.0.0` operation.

```sh
p=examples/pinned-map
input=$(mktemp)
printf '%s\n' '{"item":{"amount":9223372036854775807}}' > "$input"
atomloom hub-run local.mapper.item@1.0.0 --resolve-order \
  --pack "$p/mapper.pack.json" 9d88e9c3162549f85ecc313186bf43fb470e5d6ab8f1a621bb44defd232f77fd \
  --pack "$p/lookup.pack.json" 63bb081c796227b39fcda254a9918b53a86e1eeb3866224970a30c5eb817af7e \
  --input "$input"
rm "$input"
```

The command reads each explicit regular manifest once, checks the same
deterministic dependency plan as `hub-plan`, and runs from that compiled
local result. It rejects an unready set or missing exact target before
reading the inputs. There is no directory scan, install, remote resolution
or persistent library. The resolved set is limited to 8 MiB across all
manifests. Existing `hub-run` without the flag retains explicit
dependency ordering.

### Export a local Hub operation as one runnable document

Use the same manifest paths and exact byte pins as the example above:

```sh
atomloom hub-export local.mapper.item@1.0.0 \
  --pack "$p/mapper.pack.json" 9d88e9c3162549f85ecc313186bf43fb470e5d6ab8f1a621bb44defd232f77fd \
  --pack "$p/lookup.pack.json" 63bb081c796227b39fcda254a9918b53a86e1eeb3866224970a30c5eb817af7e \
  > mapper.loom.json
atomloom explain mapper.loom.json
atomloom run mapper.loom.json --input input.json
```

The generated JSON contains the entry and each reachable formula
definition, including alternate branches, but no unrelated operations.
It is readable by the standard bundle consumers without the original
manifests. It still requires the same exact native atom versions. Export
compiles without running any atom, installing software, or contacting a
remote registry. It checks the recompiled plan identity before emitting
the document. Local formulas are not automatically approved for sharing.

Studio can preview this document when it fits the editor limits. For a
pure text bundle, Studio's JSON download after inspection carries the
same reachable definitions, not just the entry. The original text export
still preserves source comments and visual editing. A live profile does
not receive a portable grant or any host credentials through this export.

### Export the same Hub formula together with a typed sample

For a reviewed local formula, add both `--expect-plan SHA256` and
`--workspace-inputs FILE` to the pinned `hub-export` command above.
The plan is checked before the sample file is opened. The export prints
one standard Studio workspace with the exact portable formula and sample
text. It compiles and checks types without running atoms. Normal
`hub-export` output is unchanged without those two flags.

Import the saved workspace using Studio's ordinary **Open workspace file**
option. The resulting document needs the exact native atom versions but
not the original pack manifests. Preview is a separate user action. The
workspace does contain the sample values, so review them before sharing.
The [offline standalone Workspace checker](../examples/hub-standalone-workspace/check.py)
checks the exact result after removing both source packs.

### Export exact route types without serving

`atomloom app-contract MANIFEST --lock FILE` returns the compiled typed
request and single response payload schema for every route. It includes
the method, path, plan hash, query or JSON body encoding, and response media
type. For GET, input types describe decoded query values. The command
does not dispatch any atom or open a listener. It refuses changed manifest
or dependency bytes when a lock is supplied, and accepts the same pinned
local packs as `serve`. The output is a structural AtomLoom contract, not
an OpenAPI document or an authentication grant.

The same inspection is available through
`Engine.app_contract(manifest, lock=..., pinned_packs=...)` and
`await AsyncEngine.app_contract(...)`. Both validate the returned schema
structure and exact signed integer limits before returning it.

### Compare an OpenAPI JSON declaration with a compiled app

`openapi.operations` lists method, literal path and optional operation ID
from a bounded JSON declaration of OpenAPI 3.0.x or 3.1.x.
`openapi.select_operation` selects an exact uppercase method and declared path.
An absent ID is null; IDs that are present must be unique. This is a
declared-path subset, not a full OpenAPI or JSON Schema validator. It
does not interpret server URLs, match templates, resolve references or
communicate with any endpoint.

The [offline API lint checker](../examples/declared-api-lint/smoke.py)
compares against actual `check-app` metadata without starting the app.
Both directions of drift are shown; a changed verb cannot pass merely
because its path is unchanged.

### Export a checked local formula as a pack

```sh
atomloom pack-wrap formula.loom.json \
  --id local.review@1.0.0 --operation local.review.check@1.0.0 \
  --expect-plan REVIEWED_PLAN_SHA256 --out reviewed.pack.json
```

Supply the previously reviewed compiled plan digest, separately from
the current formula file. The command reads the original local formula
once, compiles it against the stock pure registry, and wraps its unchanged
canonical plan as one exact-version pack operation. It checks that the
detached pack compiles the same plan before writing a new file. It does
not run the formula, replace an existing file, install the pack, search for
dependencies or publish anything.

The receipt gives the pack ID, exact operation, plan digest and a SHA-256
digest of the exact manifest bytes. Local consumers can use that manifest
digest as a pin. Neither digest proves publisher identity or authority.

The [independent Go consumer smoke checker](../examples/checked-pack-export/smoke.sh)
wraps the same formula twice, checks both byte and plan identity, and
executes the exact pinned operation in a separate temporary Go module.

When the source formula calls other packs, pass each local prerequisite as
`--pack FILE SHA256`. The export verifies the closed set using exact pins
and accepts them in any order. It still checks the trusted expected plan
digest before writing. Missing prerequisites, mismatched bytes and
semantic dependency changes under an old reviewed plan fail without
creating a pack file.

The exported manifest does **not** store prerequisite digests. Consumers
must supply the same separately trusted pins when running the exported
operation; the new manifest digest pins that manifest only. The dependent
export fixture verifies exactly that flow with the resolved local Hub.

### Compare two locked route contracts without executing them

```text
atomloom compare-app-contracts \
  --baseline BEFORE_MANIFEST BEFORE_LOCK BEFORE_LOCK_SHA256 \
  --candidate AFTER_MANIFEST AFTER_LOCK AFTER_LOCK_SHA256
```

For either side, add that revision's own ordered, pinned dependencies
using `--baseline-pack FILE SHA256` or `--candidate-pack FILE SHA256`.
Supply each lock pin independently. The command rebuilds and verifies
both closed applications against their locks before reporting anything.
It does not call a route, pass fixture arguments, open a listener, write
files, or activate a revision.

The report identifies the two exact locks and lists only changed literal
method/path pairs, sorted by method then path. Reasons are `added`,
`removed`, `request_encoding_changed`, `request_schema_changed`,
`response_media_changed`, `response_schema_changed`, and `plan_changed`.
A changed method is a removal and an addition. `structural_changed`
tracks route or contract changes; `shared_route_plan_changed` flags
changed plans on routes present in both revisions, including when their
structural schemas still match. A report of `unchanged` means the compiled
route contracts and their plan identities matched, not that the manifest
or locks had identical bytes. The report contains no formulas, schemas,
values, request/response bodies or local paths.

Structural comparison is not a behavioral or backward-compatibility
verdict. For a same-shape plan change, use a separate reviewed replay.
No result grants authority, approves a deployment, or replaces tests
of expected outcomes.

### Compare two locked revisions on the same suite

The [paired offline replay checker](../examples/paired-app-replay/smoke.py)
reports regressions, improvements and exact response disagreements after
checking both application locks. Equal overall scores can still mask
behavior changes. No socket is opened and neither revision is promoted.


### Serving a bundle as one application operation

An application operation can be a regular formula or the full JSON
envelope produced by `compile-text` for a `loom bundle 1` document. A route
points at the application's named operation. Its internal definitions
are compiled but cannot be routed to directly, and cannot shadow another
operation. Startup validates unused definitions too. The application host
remains pure: it does not inherit effect permission from a caller's compiler.

### Verify a relocated Hub dependency set

`hub-lock EXACT_OPERATION --pack FILE SHA256 ...` prints a canonical,
path-independent lock to stdout. Save those bytes and record their SHA-256
separately. A consumer runs
`verify-hub-lock LOCK LOCK_SHA256 --pack FILE ...` with the complete
explicit pack set in any order. It independently resolves the dependencies
and checks the root operation's compiled plan. Neither command executes an
atom, installs a pack, searches directories, nor contacts a registry.
The lock pins exact bytes, not publisher identity; use a trusted channel for
the lock digest and a trusted build for native atom implementations.
For independently signed exact locks, see [offline Ed25519 verification](signed-hub-lock.md).

### Check a locked POST request without execution

```sh
atomloom app-check-request reviewed.app.json POST /api/totals \
  --lock reviewed.app.lock.json --lock-sha256 "$LOCK_SHA256" \
  --expect-plan "$ROUTE_PLAN_SHA256" < request.json
```

This verifies the locked JSON route before reading up to 256 KiB from
standard input. It applies the route's configured record guards and formula
input types but does not run handlers, start a listener or echo request data.
The receipt identifies the admitted route and plan, not authorization, a
successful result, transport admissibility or runtime resource availability.
Use the same dependency-first pinned pack options as for `app-invoke`.
The [worked checker example](../examples/locked-request-preflight/check.py) shows
a request that is admitted but fails during actual calculation.

### Reopen a locked API route in Studio

Use `app-route-workspace` to export a reviewed pure JSON POST route with one output as a portable Studio workspace. The command checks the exact lock and plan before reading the explicitly supplied sample and refuses routes with additional record guards. It never runs the formula or starts a server. Reachable literals and the explicit sample remain in the workspace; HTTP policy and original formatting do not. See the [`app-route-workspace` parity checker](../examples/locked-route-workspace/check.py) for a synthetic export and separate replay.

### Invoke a locked JSON route without HTTP

Use `app-invoke MANIFEST METHOD PATH --lock LOCK --lock-sha256 LOCK_SHA256
--expect-plan ROUTE_PLAN_SHA256`, followed by the same dependency-first
`--pinned-pack FILE SHA256` options used for the lock. Send one JSON object
(up to 256 KiB) through stdin. Only the declared response port is returned,
as a JSON object. Wrong lock bytes, a changed application, and a stale route
pin are refused before stdin is read. No listener is created, no HTTP request
is sent, and only the compiled pure JSON route can run.

See the [archived BEA vintage route checker](../examples/bea-vintages-app/check.py)
for a reviewed `POST /vintages` that accepts only explicit typed decision
records. Source vintages remain pinned literals in the formula. Its offline
checker compares direct invocation with the stock HTTP handler in memory;
the checker does not start a server or request data from BEA.

### Export a locked app as OpenAPI 3.1

Use `app-openapi MANIFEST --lock LOCK --lock-sha256 LOCK_SHA256` with
the same dependency-first `--pinned-pack FILE SHA256` options used for
the lock. This structural export has required scalar GET query
parameters, required POST JSON objects, and the declared HTTP response
media type and payload. It does not open a listener or specify servers,
authentication, or deployment policy.

Int64 fields, including Money's `minor`, are JSON numbers with exact signed
bounds. Use a lossless JSON parser in clients that otherwise round large
integers. Money is a closed object with `currency` (three uppercase letters)
and integer `minor`. The schema does not encode every runtime check,
including duplicate keys, query string rules, numeric token syntax and
resource limits. The HTTP response schema describes the raw selected port,
not the named object returned by `app-invoke`.

For a reviewed description of fields inside a required `records` POST
input, optionally pass `--reviewed-input-schema FILE SHA256` after
`--lock-sha256` (or after `--operation-ids`) and before pinned packs.
The separately pinned declaration must name this exact method, path,
and compiled plan. It allows only closed field lists with string,
int64, or bool values. The exporter adds
`x-atomloom-reviewed-input-schema` and does not replace the standard
OpenAPI request. The declaration is documentation, not runtime validation
or a proof that the formula enforces every declared field. See the
[BEA route checker](../examples/bea-vintages-app/check.py) for separate actual
runtime checks. The [locked document parity checker](../examples/docx-odt-text-app/check.py)
also shows a POST JSON endpoint with two Base64 file inputs and a structured
paragraph comparison result, verified via native invocation and the HTTP
handler in memory. Its opt-in loopback test also checks an OS-selected
local TCP port, exact positive and negative results, and clean shutdown.
It does not publish a service or contact a provider.

To enforce that shape before calling the formula, use a version 2 app
manifest (`"schema": 2`) with an optional `request_records`
map on a POST JSON route. Each named port must already be a required
`records` input. For example:

```json
"request_records": {
  "decisions": {
    "max_items": 16,
    "fields": {"quarter": "string", "decision_unix": "int64"}
  }
}
```

Each row must contain exactly its declared fields. Only string, int64 and
bool are supported; a route can declare at most eight guarded ports, with
1–16 fields and a row limit of 1–1024 per port. Both HTTP and direct
invocation reject invalid inputs before dispatch. Standard OpenAPI
describes these enforced fields, and an optional reviewed sidecar may not
describe the same guarded port. Editing just this declaration requires a
new manifest lock even when the compiled formula is unchanged. Version 1
does not opt in and keeps its existing shape. See the
[version 2 BEA replay checker](../examples/bea-vintages-app/check-v2.py) for a
separate locked example.

### Enforce a selected record response

Manifest schema 3 can enforce `response_records` on a JSON POST route whose
selected result is already `records`. Rows must contain exactly the declared
required scalar fields (`string`, `int64`, or `bool`), with an explicit row cap.
Both HTTP and direct invocation validate the selected normalized result before
returning any successful output. An invalid shape returns a generic failure,
not partial records. Existing schema-1/2 manifests are unchanged; schema 3 may
also use `request_records`.

The app lock binds this manifest rule even if the engine plan hash is unchanged.
OpenAPI and the version-1 AppHost contract report describe the enforced output.
In Python, `app_guarded_record_output(route)` projects immutable field metadata
from a route already returned by `Engine.app_contract` or its async counterpart.
The helper does not invoke data or authorize a request. Reverse workspace export
refuses guarded replies instead of silently dropping HTTP policy. See the
[exact signed and forbidden-field loopback checks](../examples/locked-response-records/check.py).

### Enforce a selected object response

Manifest schema 4 adds `response_object` for a JSON POST route whose selected
result is already an `object`. At least one route must opt in; other routes in
the same manifest can retain their existing guards and result formats. A single
route cannot combine `response_object` and `response_records`. It can still use
`request_records`.

```json
"response_object": {
  "fields": {
    "decision": {"kind": "string", "nullable": false},
    "effective": {"kind": "int64", "nullable": true},
    "evidence": {
      "kind": "records",
      "max_items": 64,
      "fields": {"ref": "string", "effective": "int64"}
    }
  }
}
```

The result object must contain exactly its 1–16 declared fields. Scalar fields
use `string`, `int64`, or `bool` and require an explicit Boolean `nullable`
flag. Nullability permits a present JSON null, never an absent field. Up to
four fields can be bounded arrays of closed scalar rows. Their declared
`max_items` is 1–256; an empty array is allowed. The arrays, rows, and their
fields cannot be null. There are no nested objects, recursive shapes,
or arbitrary JSON Schema expressions in declarations.

HTTP and direct invocation check the complete normalized selected result
before returning it. A failure returns no partial fields or rows. The
guard does not raise global response byte limits. Reverse workspace export
refuses guarded response objects instead of stripping the guard. A schema
edit changes the required app lock, but not the formula's plan hash.

The AppHost contract describes the enforced structure and the OpenAPI 3.1
export uses type unions for nullable scalars. Exact signed int64 values are
JSON numbers; clients that round large numbers need a lossless JSON parser.
This is not an Arazzo or MCP client compatibility claim. The shape
guard does not establish formula policy, source authority, or facts about
a live system.

The Python SDK reads the closed profile from `Engine.app_contract` and
`AsyncEngine.app_contract`. `app_guarded_object_output(route)` returns
a detached, immutable projection. Pass the reviewed route as
`reviewed_route=route` to the matching `app_invoke` call to recheck the
returned object locally. The SDK rejects mismatched method, path, or
plan, malformed or unsupported shapes, missing fields, and invalid
result values. It performs one locked CLI invocation with no retry or
fallback. This checks the selected body's shape, not the name of its
CLI output key or the source provenance of a supplied route dictionary.
The trusted native CLI still verifies the pinned lock and plan, chooses
the declared output, and checks its native response shape. This SDK does not
start a listener or invoke an HTTP endpoint.

Add `--operation-ids` immediately after `--lock-sha256 LOCK_SHA256` and
before any pinned packs to include stable OpenAPI operation IDs. Each is
`method_slug_digest` (up to 64 ASCII characters). The method is lowercase.
The slug is the literal path without its first slash, with slashes and
hyphens changed to underscores, or `root` for `/`; it is truncated as needed.
The digest is the first 32 lowercase hex digits of SHA-256 over
`atomloom/openapi-operation-id/v1`, NUL, the uppercase method, NUL, and
the complete literal path. A duplicate ID is rejected rather than renamed.
IDs do not depend on route ordering, formula implementation, or the lock
digest. Changing a method or path changes its ID. IDs identify routes
within an export, not globally across apps. This option does not change
locks, the default export, or the scope of AtomLoom's strict Arazzo importer.

### Check a nested object in a JSON request

Manifest schema 5 optionally adds `request_object` for a JSON POST route
with a JSON response. Its key identifies one declared `object` input port.
The value uses the same closed field rules as `response_object`: a declared
nullable field must still appear, nested record rows reject unknown fields,
and each record array has an explicit row limit. Other top-level inputs
retain their normal checks, including a separate `request_records` rule
on a records port.

`app-check-request`, direct `app-invoke` and the HTTP entry point use the
same admission check. Contract export shows the schema rather than inferring
it from example inputs. This profile is not arbitrary JSON Schema and does
not add coercion or recursion. Changing only the guard requires a new
reviewed app lock even when the formula plan is unchanged. A guarded input
cannot be exported as a bare Workspace that would lose its validation.
Schemas 1–4 remain unchanged.

See the [locked warehouse request checker](../examples/app-request-object/check.py)
for a required nullable note, two item rows at most, and exact signed
integer handling.

### Return a generated workbook as an attachment

The [warehouse attachment adapter source](../examples/warehouse-xlsx-download/main.go)
takes an explicit JSON request with the CSV text. It uses the same pinned
Loom formula as the [standalone warehouse report formula](../examples/warehouse-csv-xlsx/flow.loom).
A small Go adapter turns the reviewed formula output into a fixed-name
`.xlsx` attachment; it sends no attachment on validation failure and
does not save the workbook on the server. It binds only to a temporary
numeric loopback port and does not add an AppHost response format, remote
authorization, or a deployment requirement.

### Turn a Studio workspace into a local JSON method

Use the [Workspace API checker](../examples/workspace-local-api/check.py)
to export a reviewed flat, pure workspace with `workspace-app`. Supply the
workspace-byte pin, the compiled-plan pin, and one existing output name.
The command emits a single `POST /api/run` manifest without running the
formula, starting a listener or embedding the workspace sample. At runtime
the method accepts the formula's typed input object and returns only the
selected output.

The manifest preserves the complete canonical formula, including any
literal constants. Output selection does not remove that source or
necessarily eliminate the other computations. Review the file before
sharing it and use the existing application lock and local serve
commands as separate explicit steps.

For a pure authored text bundle with named helpers, add a final `--bundle`
to the workspace command. See the [bundle API checker](../examples/workspace-bundle-local-api/check.py).
The exporter verifies the statically reachable closure, refuses unused or
effectful helpers, and preserves the reachable formulas and literal constants
in the manifest. It publishes only the named response; it does not run the
formula or start a listener. Reverse transfer still requires a single-output
pure route and returns portable JSON rather than original source.
