# Saved web structures

Six pure v1 narrow profiles from caller-supplied saved material, never live
requests, browser interaction, or source provenance claims.

- http.project_saved_har_size_accounting: one saved HAR-style entry, strict
  JSON up to256 KiB; request/response headersSize and bodySize exact int64
  >=-1, -1 means unavailable. Total checked sum or null when unavailable.
  Response content.size nonnegative and optional signed compression. Computes
  content size minus saved response body size when known, and match to
  compression if supplied, otherwise null. Other fields ignored; no actual
  wire/body measurement or decompression.
- api.project_saved_graphql_field_deprecations: selected saved OBJECT or
  INTERFACE introspection fragment fields array <=256, strict JSON 256 KiB.
  Unique ASCII GraphQL field names <=128 bytes, explicit isDeprecated bool,
  optional nullable reason <=2048 bytes, optional args array <=128.
  Authored field order, name, flags and nullable argument count. Reason
  content and argument values not emitted; not GraphQL validation.
- api.audit_saved_graphql_page_overlap: two explicitly supplied cursor lists
  <=256 entries, nonempty literal UTF8 up to512 bytes, no controls/U+FFFD.
  Per-list uniqueness required. Shared one-based pairs in before order and
  unmatched per-side ordinals. No cursor echo, page direction, completeness,
  overlap invalidity or source identity claim.
- html.project_authored_radio_groups: select exact unique form ID using
  saved DOM profile. Parsed input radios with explicit form match or nearest
  ancestor selected form, exact nonempty name groups (unnamed excluded).
  First encounter group ordinals, total members and authored checked/required
  counts; 512 members, 128 groups, 256-byte names without controls/U+FFFD.
  Shared bounded 256 KiB HTML, common pruned nodes. No name/value emission,
  effective checked state, validity or submission.
- xml.project_selected_leaf_int64: exact expanded name under existing
  query-name profile; each matching element must have no element children,
  canonical signed int64 decimal after stripping outer XML whitespace.
  Up to256 rows, preorder ordinal and exact number. Existing strict bounded
  XML parser, no implicit conversion of other nodes.
- openapi.project_named_additional_properties_profile: selected named
  inline object component in supported saved OpenAPI JSON <=256 KiB,
  additionalProperties absent (declared false/allow), boolean allow/forbid,
  or object of exactly one supported type keyword (typed). No refs,
  other schema keywords inspected, or actual extra-field evaluation.
