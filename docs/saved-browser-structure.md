# Saved browser structure

Six typed operations help compose inspectable formulas on a caller's saved
HTML. No browser/session/action APIs, navigation, form submission or computed
visibility, accessibility, form state, or policy. Authored labels and nav href
declarations are explicit selected source data; don't publish private captures.

- `html.project_select_option_labels(html,id)` selects one exact unique
  SELECT ID. Enumerates parsed direct options and direct optgroup options;
  label attribute takes precedence over normalized text, optional group
  label and authored selected/disabled/group-disabled flags. Does not emit
  values or compute which options would submit. 256 options and 64 KiB
  label bytes.
- `html.project_details_disclosures(html)` emits one-based preorder details
  ordinal, parent details ordinal/null, one direct summary or null, and
  authored open flag. Duplicate direct summaries refuse. 128 rows and 64 KiB
  summary bytes.
- `html.project_landmark_paths(html)` projects explicit single known role
  tokens, or selected built-in tags without a role (main/nav/aside/search).
  Nearest included ancestor ordinal and literal aria-label/null. Not an
  accessibility tree calculation. 256 rows and 64 KiB label bytes.
- `html.audit_local_fragment_targets(html)` aggregates hrefs beginning with
  literal # by unique, missing, duplicate or empty target. No URL decoding,
  canonicalization, heading-name fallback or action. Caps 1024 fragment
  occurrences and 512 bytes per literal ID/fragment.
- `html.compare_form_control_shapes(before,after,form_id)` compares the
  existing saved form inventory signatures as a multiset. Tag, literal
  name, declared type, and authored required/disabled/multiple distinguish
  records; order and values aren't compared. Returns only shared and
  before/after-only counts and equality. Existing form inventory caps apply.
- `html.project_navigation_link_groups(html)` enumerates native NAV,
  with nearest nested NAV relationships; nearest group owns each authored
  anchor with href, in parsed order. Return literal href and normalized
  label, plus authored aria-label/null per group. Caps 128 groups, 512
  links, 2048 bytes/href, and 64 KiB selected text. No target resolution.

DOM profiles are bounded (256 KiB input, 8192 visited nodes, parser depth
limit) and prune inert/foreign subtrees. Malformed, cap or cancellation
outcomes refuse without partial records.
