# Saved web audit profiles

Six pure narrow v1 operations, caller-supplied saved input only. No live
network, callback invocation, browsing or provenance proof.

- http.audit_saved_har_timing_total: reuse existing bounded integer HAR
  1.2 timing projector (<=256 entries, <=256 KiB). Sum nonnegative
  blocked/dns/connect/send/wait/receive, excluding SSL already included
  in connect. Omitted or -1 optional phases not added; count omissions,
  compare declared total and nullable SSL<=connect. Checked int64 sum.
  Reports arithmetic consistency of supplied phases, not timing accuracy.
- api.project_saved_graphql_argument_deprecations: saved OBJECT/INTERFACE
  introspection, <=128 unique fields, <=128 unique arguments per field,
  <=512 emitted pairs and <=256 KiB JSON. ASCII GraphQL identifiers
  <=128 bytes. Optional isDeprecated bool and nullable string reason
  <=2048 bytes (missing metadata remains null in output). Names and flags
  only; no reason/argument value echo or GraphQL validation.
- openapi.project_saved_operation_callback_shapes: supported saved
  selected operation, inline callback objects <=64, <=32 expressions
  each, 128 total rows, names/expressions <=128/512 UTF8 bytes without
  controls/U+FFFD. Callback and expression ordinals from literal sorted
  keys; report known HTTP method list only. Callback/Path Item refs
  rejected, other keys ignored; no expression parsing or invocation.
- html.project_authored_aria_expanded_bindings: <=128 parsed elements with
  explicit true/false aria-expanded; optional aria-controls list <=32
  literal IDs (<=4096 bytes combined, each <=256 without controls/space
  or U+FFFD). Duplicate token or referenced ID conflict; missing target
  null. Global one-based parsed element ordinals incl implied elements.
  Does not calculate accessible state or perform an action.
- html.project_authored_form_method_profiles: <=128 parsed forms;
  explicit ASCII case-insensitive get/post/dialog and urlencoded/multipart/
  text/plain enctype only, defaults GET and urlencoded if omitted.
  Reports declaration presence, known keywords and nondefault enctype
  without POST; no action URL or method dispatch. Both HTML profiles
  use shared 256 KiB bounded DOM and pruned subtrees.
- xml.project_selected_leaf_civil_dates: matching exact expanded name,
  strict existing bounded XML; matching leaves trimmed XML whitespace
  must be canonical Gregorian YYYY-MM-DD, years1–9999, <=256 results.
  Reports preorder ordinal and integer year/month/day; no timezone,
  timestamp or unrelated text.
