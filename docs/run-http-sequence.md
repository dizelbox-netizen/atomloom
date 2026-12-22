# Read the same resource twice in a formula

Use `run-http-sequence` to compare two observations or to read a bounded list
of related resources. The host supplies the exact URLs and step IDs. The
formula computes the URL with ordinary atoms. Each visit needs a separate
permission, even if the URL stays the same.

```text
atomloom run-http-sequence FORMULA --input INPUT --allow-gets MANIFEST [--bearer-stdin | --replay REPLIES]
```

## Try it offline

Save the following four files in a new directory.

**check.loom**

```text
loom 1;
formula check;
input base: string;
input item: string;
let key = url.encode_path_segment@1.0.0(segment = $inputs.item);
let target = text.concat@1.0.0(left = $inputs.base, right = $steps.key);
let before = http.get@1.0.0(url = $steps.target);
let after = http.get@1.0.0(url = $steps.target) after before;
let same = logic.equal_string@1.0.0(a = $steps.before, b = $steps.after);
output before = $steps.before;
output after = $steps.after;
output same = $steps.same;
```

**input.json**

```json
{"base":"https://example.invalid/jobs/","item":"box/7"}
```

**allow.json**

```json
{
  "schema": 1,
  "gets": [
    {"step":"before","url":"https://example.invalid/jobs/box%2F7"},
    {"step":"after","url":"https://example.invalid/jobs/box%2F7"}
  ]
}
```

**replies.json**

```json
{
  "schema": 1,
  "replies": [
    {"step":"before","body":"pending"},
    {"step":"after","body":"complete"}
  ]
}
```

```sh
atomloom run-http-sequence check.loom --input input.json \
  --allow-gets allow.json --replay replies.json
```

The result is `{"after":"complete","before":"pending","same":false}`.
The explicit `after before` dependency orders the reads. The compiler may
schedule independent steps differently from their order in the source.

## Live requests and limits

For live reads, use a trusted HTTPS destination and omit `--replay`.
Approve each URL independently of formula inputs. Supply a short-lived
bearer through stdin only as described in [run-http](run-http.md).
It applies to every approved request. The caller grants access to the
destination, including access to private hosts. Keep credentials out of
the files and command line.

* The manifest allows 1–8 distinct step IDs and one exact HTTPS authority
  (host and optional port, spelled identically). It must match the entire
  compiled read order before execution starts. Each resolved URL, including
  query and escaping, must match the corresponding permission at dispatch.
  A later mismatch stops execution. Earlier requests may already have run.
* Each read is a direct `http.get@1.0.0` or a mandatory `assert` call.
  A false assertion stops the run. Only pure operations may accompany
  the reads. Nested plans and other effects are rejected.
* A run owns one serial HTTP/1.1 transport and closes idle connections on
  exit. Reads can reuse a connection. A broken connection cannot trigger
  a second transmission of the same step. Redirects, environment proxies
  and cookies are disabled. Each read has an eight-second timeout and a
  1 MiB decoded UTF-8 response limit. The plan timeout is 30 seconds.
* The manifest limit is 128 KiB. The replay file limit is 4 MiB. Replay
  needs a body for every step in order, including an explicit empty string
  for an empty body. It makes no network request or DNS lookup. Errors
  produce no partial outputs.

Go hosts can pass a fresh registry with standard and web data atoms to
[webdata.RunHTTPSequence](../webdata/run_http_sequence.go). Set
`HTTPSequenceOptions.Gets` to the ordered `[]HTTPGet` permissions and
optionally set `Bearer` or a non-nil `Replay` slice of `HTTPReply`.
The result includes the plan hash and completed step IDs. Both modes use
the same reader descriptor and guard. The single-request `RunHTTP` API
and `run-http` command continue to require exactly one GET.
