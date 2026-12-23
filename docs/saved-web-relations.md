# Saved web relations

Six pure local transforms over explicit saved observations. Never navigate,
execute handlers, contact services, or infer actual runtime state or authority.

- `html.project_form_label_associations`: exact saved form, enumerate in-scope
  descendant supported labelable controls with authored IDs. Project ordered
  normalized explicit label-for text, never control values, input names, or
  actions. Exclude reassigned, nested-form and hidden input nodes; refuse
  ambiguous control IDs. No implicit or computed accessibility association.
  128 controls, 256 labels, 64 KiB selected text.
- `html.project_table_row_groups`: one top-level saved table index, parsed
  direct row runs and thead/tbody/tfoot ranges. Return role and zero-based
  half-open row positions, including empty explicit row groups. No span
  expansion, cell values or rendered geometry. Caps 128 groups and 256 rows.
- `http.audit_saved_exchange_correlation`: explicit unique request keys and
  response key/status rows, source-order informational counts and at most
  one terminal response per known key. Terminal 101 or 200–599; orphan
  observations counted separately, missing terminal null. No identifiers
  echoed, auth/provenance or ordering inferred across exchanges. Max 256
  requests, 512 responses.
- `http.decode_saved_proxy_status_shape`: saved Proxy-Status strict narrow
  profile: token/quoted proxy identity (not emitted), selected standard
  error atoms, optional received status and quoted details presence only.
  Unknown/duplicate parameters refuse. Caps 16 lines, 4096 bytes, 64 rows.
- `openapi.compile_saved_scalar_query_rule`: exact saved reviewed operation,
  inline query parameters only, operation overrides path-item declaration
  for same literal name. Convert supported string, boolean and explicitly
  int64 integer declarations to native closed structural rules. Unsupported
  keywords/serialization or references refuse. Max 64 declarations/scope.
  This shapes typed values, not the actual query wire or handler.
- `html.project_selected_boolean_attributes`: existing bounded selector
  engine, explicit subset of hidden/inert/disabled/required/multiple/selected/
  checked/readonly/open/autofocus/defer/async. Output presence flags (even
  attribute value false means present), caller-selected order and saved tag;
  no values, action state or policies. Existing selector bounds apply.

Invalid shapes, caps and cancellation refuse without partial output.
