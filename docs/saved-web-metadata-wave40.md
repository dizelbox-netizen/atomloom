# Saved web metadata

Pure v1 caller-supplied observations; no network, browser actions, or deployment
provenance claims. JSON inputs strict engine decoding and <=256 KiB.

- api.project_saved_graphql_possible_types: selected saved UNION/INTERFACE
  introspection fragment possibleTypes up to128, unique ASCII GraphQL
  identifiers <=128 bytes, optional kind OBJECT. Ordered name inventory,
  other keys ignored, no schema resolution or validation.
- api.project_saved_graphql_input_defaults: selected INPUT_OBJECT fragment
  inputFields up to128; unique ASCII GraphQL names, supported outer kind
  and explicit nullable defaultValue (string <=4096 bytes). Reports
  non-null/default presence and required-by-declaration bool; no default
  content, value parsing, nested wrapper evaluation or effective validity.
- html.project_authored_select_selection: exact unique select ID under
  existing selector profile; up to512 parsed descendant option elements
  (nested selects pruned), multiple attribute presence and one-based
  selected ordinals as authored. Flags multiple selected without multiple
  attribute; no inferred browser selection, form action or values.
  Shared bounded 256KiB DOM and inert markup exclusion.
- openapi.project_named_pattern_property_shapes: selected named inline object
  component in saved OpenAPI 3.1 document, patternProperties up to128
  entries sorted by literal pattern. Literal pattern <=512 UTF8 bytes
  without controls/U+FFFD, bool or object-value schema shape, optional
  one declared type enum. Other keys ignored; no regex compilation,
  matching or schema evaluation.
- http.compare_saved_validator_profiles: two closed objects etag and
  last_modified, each nullable string. Existing strict single ETag parser
  and canonical 29-byte IMF-fixdate (roundtrip, UTC) only. Reports presence,
  exact vs opaque ETag equality and date equality (null comparison if
  either absent). No headers or dates echoed, no chronological or
  representation identity/cache/freshness decision.
- http.audit_saved_preference_application: two <=128 already decoded
  closed name/value rows. ASCII field-name tokens <=128 bytes folded,
  unique within each list; nullable literal UTF8 string <=512 bytes
  without controls/U+FFFD, exact comparisons. Matched ordinals in requested
  order/value equality plus each side's unmatched ordinals. No names or
  values echoed, no header parser or effect verification.
