# Run a formula with one HTTPS GET

A trusted caller chooses one exact HTTPS URL, including the path and query.
The formula has to request that same URL. Pick a known destination yourself.
Copying an untrusted formula's URL into the allowlist gives it your network
access, including access to private hosts.

```text
atomloom run-http FORMULA --input INPUT --allow-get EXACT_HTTPS_URL [--bearer-stdin | --replay BODY_FILE]
```

## Try it offline

Save this text as `read.loom`. A flat schema-1 JSON formula works too.

```text
loom 1;
formula read;
input source: string;
let page = http.get@1.0.0(url = $inputs.source);
let clean = text.trim@1.0.0(text = $steps.page);
output title = $steps.clean;
```

Use a new directory for the two synthetic files.

```sh
printf '%s\n' '{"source":"https://example.invalid/news"}' > input.json
printf '%s\n' '  Local bulletin  ' > body.txt
atomloom run-http read.loom --input input.json \
  --allow-get 'https://example.invalid/news' --replay body.txt
```

The result is `{"title":"Local bulletin"}`. Replay supplies the raw UTF-8
body at the guarded read, with no network or DNS lookup. An empty file
supplies an empty response. The formula, input and replay files must be
regular local files.

## Read a live response

Set the input and the allowlist independently to the same approved URL and
omit `--replay`. The reader uses system TLS verification and accepts HTTP 200
with at most 1 MiB of decoded UTF-8 text. It disables redirects, connection
reuse and environment proxies. The request timeout is eight seconds.

If the endpoint requires authorization, add `--bearer-stdin`. Pipe a
short-lived token from a trusted credential provider and close the pipe.
Use a single RFC 6750 token of at most 8,192 bytes, optionally followed by
one LF or CRLF. The CLI rejects interactive terminals, extra lines and
combining a token with replay. Keep secrets out of URLs, arguments,
formulas and inputs. The reader rejects a literal echo of the token. Trust
the endpoint with the token and review the formula's output before sharing it.

The command accepts pure operations and exactly one `http.get@1.0.0`.
A direct call or a call with `assert` is allowed. A false assertion stops
execution before dispatch. Repeats, optional reads, nested plans, other
effects and URL mismatches fail. The ordinary `run` command retains its
existing permissions.

Go hosts can call [webdata.RunHTTP](../webdata/run_http.go) with a fresh
`std.Registry()` and `webdata.Register(r)`. The function adds the same
`Reader.Atom()` descriptor for both modes. Set `HTTPOptions.AllowGET`
and optionally `Bearer` or a non-nil `Replay` slice. The returned
`HTTPResult` contains the plan hash, completed step IDs in order and
outputs. The CLI prints only the outputs.
