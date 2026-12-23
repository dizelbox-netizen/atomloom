# Saved web observation records

Six pure transforms for explicitly saved input. No browser, live service,
routing, script execution, requests, credentials or provenance verification.
Selected resource locations/namespace declarations are caller data.

- `openapi.audit_saved_scalar_response_header_inputs`: exact local response
  scalar rule projection vs explicitly supplied single observations per
  case-insensitive name. Counts valid or wrong declared type, missing required
  and unlisted; no names or values returned. True/false and canonical signed
  int64 wire scalars; printable saved ASCII strings. Unlisted names reported
  but not treated as invalid declarations. 256 observations, 1024 bytes/value.
- `http.decode_saved_cache_status`: narrow saved entries in order, token or
  quoted cache identity intentionally redacted. Selected hit/fwd/ttl/stored/
  collapsed metadata, detail presence only. Reject unknown/repeated
  parameters and true-hit plus forwarding conflict. 16 field lines,
  4096 bytes and 64 entries. No actual cache state inferred.
- `xml.project_namespace_declaration_scopes`: validated XML re-read as
  authored tokens, output prefix/namespace per declaration at each one-based
  preorder element ordinal and explicit default-clearing flag. No resolving
  namespace URLs. Max 256 declarations, 256-byte prefixes, 2048-byte namespace
  spellings, 64 KiB raw strings under strict 256 KiB XML.
- `html.project_resource_declarations`: saved external script and stylesheet
  declarations in parsed order, literal targets, optional media/type and
  authored async/defer flags. Inline code is ignored; no resource load,
  eligibility, integrity or navigation. Max 128 records, 2048-byte targets
  and 64 KiB raw selected strings.
- `html.project_image_map_regions`: exactly one saved MAP matched by literal
  authored name. Direct AREA order, explicit rect/circle/poly/default shape,
  canonical signed int64 coordinates and authored alt/null. No pointers,
  clicking, geometric crossing or rendered scaling inference. Max 128
  areas, 64 coordinates each. Both HTML operations cap source 256 KiB.
- `http.compare_saved_header_occurrence_profiles`: existing strict CRLF
  header-only parser for both sides. Compare lowercase counts and emit
  added, removed or changed count rows in source order. Header values never
  returned and their changes don't affect the result.

Caps, malformed input and cancellation refuse without partial output.
