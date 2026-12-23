# Saved web extraction shape checks

Six pure operations produce closed, redacted metadata receipts. No URLs, field
names, header values, document text, attribute values or query values are
returned. They neither fetch nor prove provenance, permissions or correctness
of caller-supplied capture metadata.

- `http.audit_saved_vary_coverage(vary:array, observed_names:array)`: count
  covered/missing declared names in an explicit name-only capture inventory.
  Names are ASCII case-insensitive; repeats coalesce. A sole wildcard is a
  separate state with no coverage claim; mixed or repeated wildcards refuse.
  An empty declaration has vacuous coverage. It does not evaluate Vary values,
  cache keys, authentication or cache reuse.
- `http.audit_saved_header_shape(names:array,rules:records)`: occurrences of
  supplied field names only. Rules are closed `{name,min,max}`; normalized
  duplicate rules refuse. Count rules within/below/above inclusive limits and
  total unlisted occurrences, not field values or secrecy.
- `http.compare_content_coding_chains(before:array,after:array)`: preserve
  ordered ASCII case-insensitive explicit coding stages and multiplicities.
  Return counts, common prefix, equality, and zero-based first divergence
  (null iff equal). No wildcard or identity alias; absent lists are empty
  chains. No decoding, framing, byte identity, or support inference.
- `html.compare_selector_coverage(before:string,after:string,selector:string,
  min_matches:int64,max_matches:int64)`: reuse the bounded pure selector
  implementation with empty attribute projection and no matched text.
  Return counts and inclusive threshold flags for both sides. The same
  supported subset and parser behavior applies; no live DOM/accessibility oracle.
- `xml.audit_expanded_namespace_usage(text:string,allowed_namespaces:array)`:
  reuse existing strict bounded XML parser with namespace expansion. Count
  element/attribute names, distinct namespaces used, and unlisted usages by
  kind. Namespace declarations aren't attributes in this report; empty
  namespace is literal empty string and must be allowed explicitly. Namespace
  URIs are not dereferenced; prefixes and namespace values are not emitted.
- `url.audit_query_key_shape(query:string,rules:records)`: existing strict
  RFC-style query-pair decoder, including percent escapes and plus-to-space;
  check exact case-sensitive decoded key occurrence counts. No raw keys or
  decoded values emitted. Same closed rule/count schema as header shape. Empty
  decoded keys are allowed; control/U+FFFD keys are not.

Limits: HTTP lists 16 field lines, 4096 aggregate bytes, 64 tokens and 128 bytes
per token, outer SP/HTAB only; metadata name sets at most 256 occurrences and
128 rules, inclusive count limits in 0..256. Literal query keys/rules and
explicit namespace entries at most 1024 UTF-8 bytes, no controls or U+FFFD;
namespace allowlist at most 128 distinct entries. Inherited URL, DOM and XML
parser caps still apply. Malformed metadata, caps and cancellation refuse
without a partial receipt.
