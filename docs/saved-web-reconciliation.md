# Saved web reconciliation

Six pure operations for declared metadata and captured documents. These
receipts return only counts and flags; they do not expose captured values,
resolve references over the network, imply provenance, or prove runtime behavior.

- `openapi.compare_declared_operations(before:string,after:string)`: compare
  literal path+method declarations under the existing bounded OpenAPI JSON
  inventory. Count added/removed routes, unchanged routes with same ID
  (including both absent), routes with changed ID, and shared IDs moved
  to a different route. A move can also entail additions/changes. No
  schema, actual API compatibility, routing or invocation judgment.
- `html.audit_canonical_targets(html:string,expected:string)`: count direct
  parsed head link elements with authored ASCII-case-insensitive canonical rel
  token, empty target, literal expected target, and other targets. Set a flag
  only for one declaration matching expected. Outer HTML whitespace on href
  is ignored; expected is a nonempty literal without outer HTML whitespace.
  No URL resolution, base interpretation, route check, or fetching.
- `html.audit_label_bindings(html:string)`: classify each authored label as
  missing its for attribute, empty for, exactly one supported authored
  labelable target, missing ID, duplicate ID, or non-labelable target.
  Literal case-sensitive IDs, hidden input excluded. No implicit nested
  label association, custom-element, computed state, or accessibility analysis.
- `html.audit_image_alt_coverage(html:string)`: count parsed HTML img elements
  with missing, HTML-whitespace-only, or nonblank authored alt. No image
  fetching, rendering, alternate-text quality, or accessibility conclusion.
- `xml.audit_direct_child_cardinality(text:string,parent:object,child:object,min:int64,max:int64)`:
  compare closed expanded name selectors `{local,namespace}` against existing
  strict parsed XML. For every matching parent count direct matching child
  elements, not descendants, against inclusive bounds 0..16000. A no-match
  document reports zero parents, not evidence of a satisfied rule. Report
  below/within/above counts and total matching direct children.
- `url.compare_query_multisets(before:string,after:string)`: compare decoded
  literal key/value pair multiplicities, independent of order. Percent decode,
  plus-to-space and missing equals behavior follow existing bounded query
  parser. Report intersection size and before/after-only occurrences and
  equality. Not URL or signature canonicalization or equivalence for arbitrary
  APIs; order may matter to the actual service.

The HTML operations use bounded tolerant HTML parsing (256 KiB source,
8192 visited nodes, inherited depth cap); foreign, script, style and template
subtrees are pruned, and parsed first attributes apply. Canonical targets are
capped at 2048 bytes, label IDs/references at 512 bytes. Other operations inherit
their existing strict parser caps. Invalid descriptions, cap breaches and
cancellation refuse without partial output.
