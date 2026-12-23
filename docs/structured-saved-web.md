# Structured saved web composition

Six bounded operations that produce inspectable local metadata. No fetch,
credential handling, scheduling, execution or runtime compatibility claim.
HTML text and Link targets are intentionally selected source data; do not
share private captures or addresses.

- `html.extract_heading_sections(html)` partitions saved authored text after
  the first heading into consecutive heading-to-next-heading sections.
  Ordered records include ordinal, level, heading, and body. Ignores preamble,
  head and inert subtrees; joins whitespace-normalized text-node pieces with
  spaces (not browser-visible layout). Bounds 128 sections, 16 KiB raw body
  per section and 128 KiB JSON output under the existing bounded HTML parser.
- `html.evaluate_selector_contract(html,rules)` evaluates up to 16 closed
  named rules {name,selector,min,max}; inclusive count limits 0..256.
  Returns ordinal, caller-named rule, match count, and within flag, not
  selector text, selected attributes or values. Unique names, 128 KiB source,
  inherited strict selector-profile caps.
- `xml.project_expanded_ancestor_paths(text,target)` returns one ordered
  occurrence record per matching expanded name; ancestor list excludes the
  target and is in root-to-parent order (empty for a root match). No XML
  values or attributes; inherited strict parse bounds plus 256 matches and
  128 KiB result.
- `openapi.project_response_status_intervals(text,method,path)` projects
  contiguous half-open spans over statuses 100–599 under exact, class
  wildcard, and default precedence. Uncovered statuses carry null.
  Reject references or unsupported response keys; max 128 declarations.
  No handler, schema, implementation or actual status claims.
- `http.project_cache_control_budget(values,scope)` projects declared
  max-age and, for explicit shared scope, s-maxage precedence. Returns
  seconds/null, basis, and private/no-cache/no-store/must-revalidate flags
  separately. Known duplicates, conflicting public/private, unsupported
  qualified flags, or malformed budgets refuse; unrelated directives do
  not enter the projection. Does not decide reuse or freshness.
- `http.project_link_relation_targets(value,relation)` projects strictly
  parsed saved Link rows for one supported lowercase relation, retaining
  order, one-based field ordinal, literal href, and declared media type.
  Duplicate hrefs are preserved. No resolution, downloading, provenance
  or redirect inference; existing bounded parser and relation subset apply.

Malformed inputs, unsupported profile shapes, hard caps and cancellation
return no partial records.
