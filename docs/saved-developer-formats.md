# Redacted audits of saved developer formats

These operations are pure. They never read project files, evaluate an
assignment, run Make or Git, fetch a schema, start a test, or interact with
a JSON-RPC peer. Supply only authorized saved input. Output contains counts,
zero-based positions and fixed labels, not field names, identifiers,
paths, messages, secrets or object IDs. All contracts are v1.0.0.

- **config.audit_dotenv_keys(text)** audits a line-oriented assignment subset:
  LF/CRLF, optional leading horizontal whitespace, blanks and whole-line
  comments, and exact ASCII NAME=value (no export or whitespace before =).
  Values are opaque single-line text; quotes and # after = remain literal.
  It reports duplicates and syntactically empty values, not a shell parser,
  interpolation, effective environment, or secret detector.
- **test.audit_junit_summary(text)** counts actual test cases, failure/error/
  skipped markers and mismatched declared counters in one testsuite or an
  aggregate testsuites wrapper with sibling suites. The root's aggregate
  totals are checked independently of suites. Single markers only, optional
  properties and output text, no namespaces, entity declarations, external
  resources, arbitrary extensions or nested suites. Runtime/durations,
  detailed diagnostics and all element contents are not reported.
- **build.audit_make_depfile(text)** reports ordered target/dependency counts
  and repeated dependency tokens in a narrow compiler depfile subset.
  LF/CRLF with backslash continuations, multiple targets, empty prerequisites,
  and escaped spaces, backslash, hash and colon are supported. Make variables,
  comments, rules with recipes/patterns, order-only prerequisites and other
  unsupported syntax are rejected. Paths remain literal and are never opened.
- **api.audit_saved_jsonrpc(rows)** correlates normalized two-key observations
  (kind and id) for a single caller-selected direction/connection. Requests,
  results and errors have a string or int64 ID (the two kinds never alias);
  notification has null ID. Within the transcript a request ID may appear
  only once. Reports matched error replies, unmatched and duplicated replies,
  and requests still open. Does not ingest packets or accept request bodies,
  infer transport completeness, or execute a method.
- **git.audit_saved_submodule_status(text)** summarizes the four saved
  submodule-status leading flags (space, -, +, U). Object ID must have the
  expected lowercase 40- or 64-hex framing and is otherwise opaque. The
  printable remainder is treated as a nonempty record label; path and
  descriptive suffix are neither separated nor disclosed. This does not
  verify Git objects, recurse, initialize, or change a checkout.
- **quality.audit_saved_sarif_results(text)** reports SARIF 2.1.0 result level
  counts; omitted level is warning, and a result with one or more explicitly
  accepted suppressions is counted once. Only version/runs/results/level/
  suppression status are used. Extra metadata is not echoed or interpreted.
  This is a bounded integer-only JSON audit of those fields, not full SARIF
  schema validation, vulnerability detection, or verification of findings.
  Omitted suppressions status does not count as explicitly accepted.

Text cap is 128 KiB. Record counts are capped at 512 (SARIF additionally
64 runs, 32 suppressions per result; XML additionally bounds tokenizer work).
Invalid input, overflow of the supported profile, cancellation and cap
failures yield no partial report.
