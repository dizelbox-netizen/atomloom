# Typed transforms for saved web data

Six pure operations operate on explicit caller-supplied bytes or metadata. No
fetching, browser execution, credentials, provider authority, inferred fresh
quota, or provenance. In particular, XML text projections intentionally
return caller-selected source data; don't select private text for a public
workflow.

- `http.decode_accept_ranges(values:array)` returns ordered
  `{type,subtype,quality_milli}` records. Narrow Accept subset: media ranges,
  exact and subtype/all wildcards, ASCII token names, optional lowercase
  `q=` and exact 0..1 with at most three decimal digits. No quoted values,
  media parameters or duplicates. Field-line max 16, raw 4096 bytes,
  at most 64 ordered ranges. An absent list is empty.
- `http.choose_offered_media_type(values:array,offers:array)` picks one
  zero-based caller offer index (or null), returning `selected`,
  `quality_milli`, and `specificity` (2 exact, 1 type wildcard, 0 global).
  Most specific matching range overrides more general ones even when q=0.
  Compare positive quality, then specificity, then original offer order.
  No Accept means global q=1000; offered values are concrete media without
  parameters (1..64 distinct case-folded offers). This is a documented
  local selection policy, not complete HTTP negotiation.
- `http.normalize_rate_limit_counters(limit,remaining,reset,reference_unix,
  reset_kind)` uses exact nonnegative int64 counters plus explicit
  `unix_seconds` or `delay_seconds` mode. Return normalized absolute reset,
  nonnegative seconds until reset, reset-reached flag, limit, remaining and
  derived used count. Overflow or inconsistent counters refuse. This does
  not parse vendor headers, infer quota over time, or recommend retries.
- `html.extract_time_values(html:string)` returns ordered `{kind,value}`
  for HTML time elements: exact date, UTC-second timestamp, or absent
  datetime (`unspecified`/null). Unsupported authored datetime values refuse;
  visible text isn't inspected or returned. Max 256 elements.
- `html.extract_schema_type_records(html:string)` enumerates HTML
  `itemscope` with one-based scope ordinal and ordered type names, limited
  to literal HTTP(S) schema.org/alphanumeric type declarations. A scope
  without a type has an empty array. Duplicate types or unsupported URLs
  refuse; no schema.org lookup, qualification, properties, IDs, or values.
  Max 256 scopes, 16 types per scope.
- `xml.project_direct_child_text(text:string,parent:object,columns:records)`
  returns ordered rectangular records from matching expanded parent names.
  Names use existing `{namespace,local}` selectors; each column is closed
  `{name,output}` (1..32 unique name bindings/output keys). For each
  matching parent, read one direct leaf child's exact parsed text; absent
  yields null, empty yields empty string, duplicates or nested selected child
  elements refuse. No attributes or nested descendants are projected.
  Inherits XML limits and adds 256 records, 8192 bytes per cell, and 256 KiB
  total JSON output.

HTML uses the saved tolerant parser, prunes scripts/styles/templates/foreign
namespaces, and bounds input to 256 KiB and visited nodes to 8192. All operations
fail closed on relevant schema, syntax, cap and cancellation errors.
