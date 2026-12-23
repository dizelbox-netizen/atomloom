# Audit a saved conditional response

`http.audit_saved_conditional_response@1.0.0` is a pure projection over saved metadata. The caller asserts one existing selected representation for the same resource, variant, and coding, one conditional exchange, no other relevant request preconditions, and a meaningful observed body byte count. The atom does not fetch or prove those assertions.

Inputs:
- `method`: exactly `GET` or `HEAD`;
- `request_values`: one saved If-None-Match field string: a wildcard or a nonempty list;
- `current_values`, `response_values`: one saved ETag field string each, both required;
- `status`: exact int64 **observed** 200 or 304 only;
- `body_bytes`: exact signed int64, nonnegative, caller-counted observed body bytes, **not** a Content-Length header (which can describe a representation on HEAD and 304).

The inherited strict parser admits a narrow printable ASCII ETag subset, at most 255 opaque bytes per tag, 32 request list entries and 8 KiB per field. Multiple field instances, malformed or missing fields, unsupported methods/statuses, negative counts or caps reject the whole input.

The closed receipt has `condition_matched`, `match_basis` (`wildcard`, `weak`, or `none`), `expected_status` (304 on match, 200 otherwise) and `status_consistent`, `etag_consistent`, `body_consistent`, `consistent`. The ETag check compares both the parsed weak flag and the opaque text exactly (outer OWS does not matter); this is distinct from weak If-None-Match condition matching. Body consistency requires zero observed bytes on HEAD or an observed 304. A GET 200 may report zero or more bytes. The final boolean is the conjunction of all three consistency flags; a valid mismatch returns flags, not a partial result.

This is a narrow metadata consistency check, not a complete HTTP validator, cache decision, integrity test, proof of body bytes, or provenance verification. It returns no header values, tag text, body bytes or raw observed body count.
