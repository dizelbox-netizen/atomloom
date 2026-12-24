# Saved web declarations

Pure v1 narrow profiles over explicitly supplied saved content; no network,
browser actions, remote references, or claims of live conformance.

- html.project_select_optgroup_ranges chooses exact unique select ID using
  existing selector profile; groups in parsed order and half-open option
  ordinal ranges (zero-based across all options incl ungrouped); declared
  label and disabled presence only. 128 groups, 512 options, 1024-byte
  UTF8 labels without controls/U+FFFD. No values or effective disabled state.
- html.project_authored_image_dimensions emits image ordinals and canonical
  decimal width/height 0–32767 (null absent), max256 images. No loading,
  src values or rendered dimensions. Both HTML profiles use shared 256 KiB
  DOM bound and ordinary pruned subtrees.
- openapi.project_saved_parameter_serialization selects a supported saved
  operation, inventories path item then operation parameters with
  operation overrides by exact name/location (headers ASCII/Unicode lower
  folding as Go strings.ToLower); duplicates at a level conflict.
  Inline non-content/non-ref only, 128 per level and result, <=128-byte
  UTF8 names without controls/U+FFFD; supported path/header/query/cookie
  styles, default form for query/cookie, simple otherwise, explode default
  true only for form. No value serialization or type/style compatibility
  inference. Reports declaration metadata and parameter names.
- openapi.project_named_scalar_enum selects an inline component exactly
  type and enum keys in supported saved OpenAPI 3.0/3.1 JSON <=256 KiB.
  String/integer/boolean, homogeneous nonempty unique values up to128,
  strings <=1024 bytes without controls/U+FFFD; signed int64 exact.
  Retains declaration order, not schema validation or reference resolution.
- http.project_saved_csp_directive_shape parses up to16 saved fields of
  <=8192 ASCII bytes, semicolon separation and whitespace tokens, comma
  rejected, empty directives ignored, allowlisted directive names,
  case-folded; up to256 rows and128 value tokens per directive.
  Reports duplicate-at-field presence, names and token counts only.
  Does not inspect/validate values or assess effective security policy.
- http.audit_saved_age_progression accepts up to256 closed tick/age rows,
  explicit nonnegative int64, strictly increasing ticks in same units
  as ages. Labels initial/decrease/slower/equal_elapsed/faster vs prior
  observation. No cache freshness, clock correctness, representation
  identity or cause inference.
