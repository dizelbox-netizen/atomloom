# Saved web evidence profiles

Six pure v1 narrow saved-input operations. No network, browser action,
remote schema resolution, or deployment/provenance assertions.

- api.audit_saved_graphql_error_data_paths: traverse each supplied error's
  path against saved data as object (or null/absent). Strict JSON <=256 KiB,
  <=128 error objects with nonempty message; optional nonempty paths
  <=64 ASCII GraphQL name segments (<=128 bytes) or nonnegative int64
  array indexes. Report path-absent, data-absent, null ancestor, missing,
  container mismatch, resolved null or resolved (underscore keys),
  and matched segment count. No payload/message/path token echo, no
  judgment that a null ancestor is a GraphQL violation.
- api.project_saved_graphql_field_type_inventory: selected OBJECT or
  INTERFACE fragment, <=256 unique ASCII GraphQL fields, reified closed
  kind/name/ofType chain <=16 LIST/NON_NULL wrappers, consecutive NON_NULL
  refused, terminal named output kind (SCALAR/OBJECT/INTERFACE/UNION/ENUM).
  Names <=128 bytes; saved JSON 256 KiB. No full schema validation.
- html.project_authored_aria_live_regions: up to128 parsed elements with
  explicit aria-live off/polite/assertive; optional exact booleans atomic
  and busy, optional aria-relevant <=128 bytes containing unique supported
  keywords (all alone). Reports literal flags and one-based parsed element
  ordinal incl implied tags. Shared 256 KiB bounded DOM and pruned inert
  node categories. No computed accessibility tree or behavior.
- openapi.project_named_object_cardinality: selected inline named object
  component, supported OpenAPI 3.0/3.1 JSON 256 KiB, name <=128 bytes,
  nonnegative exact int64 minProperties/maxProperties, defaults 0/null,
  inverted range refused. Other schema keywords ignored; no schema validity
  inference, property evaluation or ref resolution.
- http.compare_saved_content_disposition_metadata: compare two saved
  one-value fields using existing strict Content-Disposition filename
  parser (including extended precedence). Emit disposition equality, name
  presence and exact effective filename/source equality, null if either
  missing. Names never emitted; no files touched, no trust/provenance claim.
- xml.project_selected_leaf_decimal_parts: exact expanded name in strict
  bounded XML, matching nodes must be leaves, strip outer XML whitespace.
  Optional minus, whole digits with no leading zero except zero, optional
  point and nonempty fractional digits, at most256 total digits; no exponents.
  Signed coefficient decimal string strips leading zeroes (zero sign
  collapsed) with exact authored fractional scale, <=256 rows in preorder.
  No floating conversion or unrelated text.
