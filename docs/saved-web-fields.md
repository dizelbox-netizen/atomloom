# Saved web field profiles

Pure v1 caller-provided saved observations; never fetch, submit, resolve remote
references or assert deployment/provenance.

- http.verify_saved_content_digest verifies supplied decoded bytes (canonical
  Base64, up to 256 KiB) against 1–2 separately supplied exact sha-256=:...:
  or sha-512=:...: members. Required canonical Base64 with exact digest length,
  no whitespace, duplicate/unknown algorithms refused. Per-member order and
  match only, no actual digest/payload echo. This is byte equality evidence,
  not origin, integrity of the transport, or authentication.
- api.project_saved_graphql_error_paths inspects a strict JSON object up to
  256 KiB, optional errors array 1–128 error objects with nonempty messages;
  optional paths 1–64 segments, nonnegative int64 indexes or nonempty UTF-8
  string segments <=128 bytes without controls or replacement characters.
  Emits path presence and segment-kind counts, never message/names/indexes.
  Not GraphQL validation or execution.
- api.audit_saved_jsonapi_sparse_fields examines primary and included resource
  objects (128 each, strict JSON 256 KiB). Caller-provided type-to-field lists
  (64 types, 128 fields per type) define allowed names, exact and case-sensitive;
  duplicate names conflict. Counts distinct attributes and relationships
  (128 each), cross-kind duplicate names conflict. Fieldset absent produces
  null outside count. No required-field semantics, linkage, or resource
  identity checking; names and values are not emitted. Type/field names
  nonempty UTF-8, <=128 bytes, without controls or replacement characters.
- html.project_form_submit_override_presence inventories 128 parsed buttons
  with submit or omitted/empty type and inputs with submit/image type,
  ASCII-case-folded authored type, never effective behavior. Presence only
  of form/formaction/formenctype/formmethod/formnovalidate/formtarget, not
  values or effective authority, no submission. Existing bounded HTML
  parsing (256 KiB) and pruned subtrees.
- xml.project_xlink_declaration_shapes inventories expanded XLink namespace
  attributes in preorder, explicit known type required and closed known
  attribute names; reports their presence only, not values or XLink
  semantics/requiredness/resolution. Max 256 rows under existing XML
  parser limits.
- openapi.project_named_integer_constraints projects an inline selected named
  OpenAPI 3.1 component with type integer, optional format int64, and only
  minimum/maximum/exclusiveMinimum/exclusiveMaximum/multipleOf. Exact signed
 64-bit values (positive multipleOf), null for absent; strict closed schema
  subset. No validity/satisfiability inference or reference resolution.
