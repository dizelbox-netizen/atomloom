# Saved configuration and diagnostic audits

Six v1.0.0 pure operations; no execution, path access, glob evaluation or
network. Reports contain only counts, zero-based physical line positions,
fixed severity labels or numeric diagnostic codes. No commands, environment
values, paths, messages, patterns or aliases are returned.

- **git.audit_saved_ignore_rules(text)** classifies saved noncomment rules
  for initial negation, leading slash, unescaped trailing slash, and escaped
  exclamation/hash prefix. Trailing unescaped spaces are ignored; no rule
  matching, precedence or tracked-file claims.
- **build.audit_saved_dockerfile_stages(text)** recognizes single-line FROM
  stage declarations, optional platform and AS alias, global ARG lines and
  counts stage instructions. Repeated aliases are case-folded evidence only.
  Parser directives, continuations and heredocs are unsupported.
- **config.audit_saved_cron_table(text)** recognizes five numeric user-crontab
  fields and an opaque nonempty command, with ranges, lists and steps.
  Separately counts environment assignments. No named dates, macros,
  username interpretation, timezone conversion or schedule evaluation.
- **config.audit_saved_java_properties(text)** inventories a narrow subset:
  comments, assignment by first unescaped colon/equal/space, continuation on
  odd trailing backslashes, and escaped key punctuation. Tracks duplicate
  decoded keys and empty values without exposing them. Unicode key escapes
  are unsupported; value escapes are opaque apart from continuation.
- **build.audit_saved_tsc_diagnostics(text)** inventories single-line plain
  TypeScript diagnostics with optional file(line,column) prefix and
  error/warning TS code. Reports severity, code, ordinal and location-present
  flag, never path, positions or messages. No pretty/ANSI or multiline format.
- **config.audit_saved_systemd_unit(text,singleton_keys)** counts sections and
  assignments, reports empty assignments and duplicate (section,key) for the
  caller's exact singleton roster. Repeated section headers share a group.
  Does not infer reset semantics, expand values or resolve effective settings.

UTF-8 and LF/CRLF accepted; inputs bounded to 128 KiB, 512 physical lines and
8192 bytes per line. Malformed, canceled and oversized input yields no
partial report.
