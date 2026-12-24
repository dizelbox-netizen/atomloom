# Saved web context profiles

Six narrow pure v1 operations, no fetch, action dispatch, credential handling,
server validation or live provenance claims.

- http.project_saved_sse_id_trail accepts <=256 explicitly selected saved ID
  updates as closed id rows, null carries, empty resets, nonempty replaces
  or repeats. Initial and each ID <=512 bytes, literal UTF-8, no controls or
  U+FFFD. Output per-row transition, current ID presence, and last update
  ordinal (zero for initial); no tokens, no SSE parser or reconnect.
- api.project_saved_graphql_enum_inventory takes an introspection enum object
  (kind ENUM, enumValues array up to128, JSON<=256 KiB), exact ASCII GraphQL
  names <=128 bytes, unique, explicit boolean isDeprecated, optional nullable
  reason string <=2048 bytes. Output authored name, deprecated and reason
  presence only; other keys ignored, no live introspection or semantic checks.
- api.audit_saved_graphql_argument_requirements accepts <=128 closed
  name/non_null/has_default declarations and <=128 supplied ASCII GraphQL
  argument names, unique each, names <=128 bytes. Required iff declared
  non-null and no default. Missing/unknown one-based ordinals and known
  supplied count only; no supplied values/default evaluation.
- html.project_authored_language_scopes reports <=512 parsed elements,
  nearest authored lang ancestor (incl self), parent and scope ordinals
  including implied tags. Null absent, literal empty resets, named tags
  narrow alphanumeric subtags of1–8 ASCII bytes, total <=128. Does not
  implement BCP47 validity, case canonicalization or browser language.
- html.project_authored_dialog_commands reports supported literal button
  show-modal/close/request-close command only, other commands ignored.
  Explicit commandfor ID up to256 bytes, literal nonempty UTF8 without
  whitespace, control or U+FFFD. Duplicate referenced ID conflict; missing
  and non-dialog distinct, authored open presence for dialog only. <=128
  results, no invocation or ID/value echo. Both HTML operations use shared
  bounded 256KiB parser and pruned inert markup categories.
- xml.project_leaf_whitespace_profiles emits preorder ordinal of each parsed
  element without element children, plus UTF8 byte count, four XML whitespace
  character count (SP HT LF CR) and remaining rune count. <=256 leaves under
  existing strict XML limits. Counts parsed direct character data, not exact
  wire bytes, comments or parent mixed content; emits no text.
