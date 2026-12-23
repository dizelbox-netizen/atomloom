# Saved authored web data

Six pure transforms over caller supplied local data. No fetching, browser
state, execution, credential capture, or actual policy/compatibility claims.
Selected text, URLs and JSON data can be private.

- `http.project_saved_problem_metadata`: bounded strict JSON saved problem
  object against explicit caller observed status. Emits type class
  (implicit/about:blank/other), explicit title/null, declared status/null
  and equality/null; it does not echo type URI, detail, instance or
  extension values. Validates standard member shapes only, not full
  problem specification. Max 64 KiB body and 512-byte title.
- `openapi.bind_saved_json_response_body`: select literal exact status
  declaration for one local method/path, compile existing strict closed
  scalar JSON profile and bind supplied body with exact JSON kinds and
  required keys. No 2XX/default fallback or request. Max 128 KiB body.
- `html.project_authored_meter_progress`: authored canonical signed integer
  value/min/max fields, missing values null and explicit inconsistent bounds
  refused. For progress, explicit min is outside profile and negative value
  or nonpositive max refuses. No defaults/clamping or computed progress.
  256 rows under bounded 256 KiB HTML.
- `xml.group_leaf_values_by_parent_name`: select exact expanded target leaf
  name and group text by its immediate parent's expanded name (null for
  matching root). First group order and child occurrence order retained.
  Refuses matching nonleaf. Max 128 groups, 256 values, 8192 bytes/value,
  64 KiB aggregate raw text and names.
- `http.decode_saved_structured_boolean_dictionary`: strict boolean-only
  saved structured dictionary profile, per-member key and value in wire
  order; bare key means true, explicit values ?0 and ?1. Duplicate keys,
  member parameters and other bare item types refuse. 16 lines, 4096 bytes,
  64 members. Not full Structured Fields.
- `html.project_authored_quotation_sources`: saved q and blockquote text
  (including nested text), each one's original authored cite/null and
  nearest quotation parent ordinal. No citation verification or URL
  resolution. Bound 128 records and 64 KiB selected raw text/cites under
  existing bounded HTML parser.

Malformed inputs, cap violations and cancellation refuse without partial
output.
