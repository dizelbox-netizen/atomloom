# Saved response and document comparisons

Six pure transforms over caller-supplied data. No fetching, browser,
validating live services, relative network authority, caching policy decisions,
credentials or observed provenance. Selected label text remains caller data.

- `http.decode_saved_priority_metadata`: strict declared Priority u/i
  subset only. Urgency 0–7, incremental bare or ?0/?1, missing null, no
  unknown/repeated parameters or behavioral/default inference. 4 lines,
  512 aggregate bytes.
- `http.compare_saved_vary_dimensions`: explicit unique case-folded names,
  compare supplied before/after ordered ASCII value lists exactly for those
  names only. Absent vs present empty list differ. Return only class counts
  and literal equivalence, never names/values or cache-reuse permission.
  Bounds 64 dimensions per side, 32 values/name, 4 KiB value bytes.
- `html.project_form_scalar_constraints`: exact saved form, direct-scope
  descendant number/range inputs, explicitly authored canonical integer
  min/max/positive step or step=any. Excludes reassigned scope and input
  values. No computed validity, default range or submission. Max 128 rows.
- `html.project_authored_labelledby_text`: resolve one exact saved target
  ID's literal ordered aria-labelledby IDs to normalized saved text of
  matching elements. Reject duplicate/unknown/self targets, no recursive
  accessible-name calculus or visibility evaluation. Max 32 refs and
  32 KiB text. Both HTML operations use the bounded saved 256 KiB parser.
- `xml.project_inherited_language_records`: exact expanded target
  occurrences, tracked xml:lang declaration through ancestor scope. Empty
  declaration resets language (null with source ordinal), absent inheritance
  gives null/null. Keep literal language spelling, no registry claims.
  Max 256 rows and 16 KiB language values under strict XML parser limits.
- `openapi.audit_saved_response_media_profile`: combine exact caller
  status selection with local exact/range/default declaration and saved
  body-present flag/single Content-Type. Compare normalized concrete media
  only, no schema, caller policy or runtime behavior. No selected response
  means inconsistent; absent body under a declaration is permitted in this
  narrow metadata check. Inherits existing bounded local declaration parsers.

Malformed input, caps and cancellation refuse without partial results.
