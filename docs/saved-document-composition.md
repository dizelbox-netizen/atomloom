# Saved document composition

Six pure typed transforms. They don't fetch, execute, schedule, authorize, or
claim that caller-supplied material is authentic. HTML labels, XML names and
OpenAPI header names are intentional output, so review the selected data before
sharing it.

- `html.extract_definition_list_groups(html,index)`: select an authored saved
  DL by zero-based parsed preorder index; group consecutive direct DT terms
  followed by DD definitions, preserving multiplicity and markup-normalized
  text. Empty lists return empty; orphan definitions, unfinished groups,
  nested lists inside values, and wrapper forms refuse. Caps: 128 groups,
  32 terms and definitions per group each, 64 KiB raw text.
- `html.build_heading_hierarchy(html)`: use the existing saved heading
  extraction order and text normalization. One-based record ordinals,
  parent nearest preceding still-open shallower heading or null. Skipped
  levels do not synthesize headings. Max 256 headings. Both HTML transforms
  cap source at 256 KiB and use the existing bounded tolerant parser.
- `http.decode_accept_language_ranges(values)`: ordered lowercase basic
  ranges or standalone wildcard, exact q scaled to 0..1000; defaults to 1000.
  Narrow unquoted lowercase q parameter only, up to three decimal digits;
  rejects duplicate folded ranges, no registry lookup or negotiation.
  16 lines, 4096 raw bytes, 64 ranges, 63 bytes each.
- `http.evaluate_saved_retry_window(values,reference_unix,earliest,deadline)`:
  existing bounded saved Retry-After parser, explicit nonnegative ordered
  Unix seconds. Return the first second satisfying both the parsed wait and
  earliest, with inclusive deadline, or null plus false if infeasible.
  Arithmetic overflow likewise means no representable eligible second.
  This is metadata math, not retry policy or a scheduled action.
- `openapi.project_declared_response_headers(text,method,path,status_selector)`:
  for one exact locally declared response, sorted lowercase header name and
  required flag only. Exact selector, no fallback or reference resolution;
  no examples, response values or schemas. Max 128 responses/headers each;
  rejects case-folded duplicate names, non-token names and malformed required.
- `xml.project_expanded_child_sequence(text,parent)`: for each matching
  expanded parent name in preorder (one-based ordinal), give ordered direct
  child element names as `{local,namespace}`, including repeats and empty
  lists. No text, declarations or attribute values. Max 256 parents,
  256 children per parent, and 64 KiB aggregate name bytes plus per-entry
  overhead under inherited strict parser limits.

Malformed supported inputs, hard caps and cancellation refuse without
partial output; unsupported profile features are not silently interpreted.
