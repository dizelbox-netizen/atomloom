# Saved evidence topologies

Six pure strict profiles for caller-supplied saved data. No source observations
are fetched and no authorization, entity uniqueness, or validity is inferred.

- **api.audit_saved_offset_pages** accepts 0–256 closed offset/observed_count
  rows and one explicit nonnegative int64 total. Unique offsets, intervals
  wholly inside [0,total), zero counts allowed and counted separately. Returns
  union covered slots, count of nonempty pages overlapping earlier sorted
  pages, and ascending maximal half-open gaps. Sorting is by offset, not
  arrival, and coverage is about positions, not item identity or snapshot
  consistency.
- **http.audit_saved_content_decode_stages** accepts up to 32 application-order
  coding tokens and the same number of caller-supplied closed decode-stage
  rows (coding, input_bytes, output_bytes), plus counted wire/body bytes.
  ASCII token case folds; identity and wildcard excluded. Checks reverse
  coding order, input/previous-stage byte-count continuity and final byte
  count by booleans only. Byte counts are exact nonnegative int64. No codecs,
  body inspection, resource safety, or provenance proof.
- **html.project_authored_popover_bindings** emits up to 128 button/input
  elements with popovertarget; literal ID up to 256 bytes, parsed global
  lookup, duplicate referenced IDs conflict, empty/control/Unicode whitespace
  or replacement-character IDs rejected. Target state missing, not_popover,
  or popover (known modes auto/manual/hint, empty means auto); known actions
  toggle/show/hide, omitted or empty means toggle. Unknown tokens refuse.
  No actual invoker validity, event dispatch, ID strings or text.
- **html.project_table_column_group_ranges** selects a zero-based parsed table
  (index 0–255), walks direct colgroups and direct col children, and reports
  one-based group ordinals and zero-based half-open widths. Missing spans
  default to one; strict canonical 1–1000. Explicit group span with col
  children conflicts. 128 groups and 4096 columns total. No table grid
  layout/width measurement or cell contents.
- **html.project_authored_direction_scopes** emits up to 512 parsed elements
  in preorder with parent ordinal, authored setting and nearest authored
  scope (null absent). Strict ASCII case-insensitive ltr, rtl, auto; no
  authored setting means carry the prior scope; auto is not resolved.
  No text, implicit bdi direction, CSS, or browser-computed semantics.
  All HTML profiles use the 256 KiB bounded parsed DOM and shared pruned
  script/style/template/noscript/foreign subtrees. Their element ordinals
  include implied elements.
- **openapi.project_saved_security_requirement_shape** uses the bounded
  supported OpenAPI JSON selector and reports whether operation, root, or
  no declaration supplies the observed requirement list. Up to 64 ordered
  alternatives, 32 scheme entries per alternative, 32 unique scope strings
  per scheme; names/scopes max 128 bytes, nonblank, valid UTF-8 without
  controls or U+FFFD. Only counts and empty requirement flags are emitted;
  within an alternative scope counts are sorted, not bound to names. An
  explicit empty operation list overrides root. Does not resolve security
  schemes, inspect credentials, infer granted access, or enforce policy.
