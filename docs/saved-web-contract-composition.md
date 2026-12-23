# Saved web contract composition

Pure transforms over explicit saved bytes and declarations; no requests,
live connections, file writes, scheduling, or authenticity inference. The
query/body decoders return intentionally selected caller-supplied payloads,
so review their audience before sharing them.

- `openapi.prepare_saved_scalar_query`: sort and URL-encode explicit scalar
  values into query text without a leading question mark or origin. Admit only
  if the exact local inline OpenAPI query binder decodes back to identical
  scalar types/values (including canonical int64). Same exact literal
  operation, no unknown inputs/defaults. 64 values and 8 KiB unencoded inputs
  plus inherited bounded query limits.
- `openapi.audit_declared_request_media`: exact saved operation body
  declaration vs caller-supplied body presence and optional Content-Type.
  Returns presence, required and normalized media-match booleans (null match
  when Content-Type is absent). No payload parsing, schema validation, or
  dispatch. A missing optional body is admitted even with a declaration;
  a present body needs a declared matching media type.
- `http.decode_saved_sse_events`: bounded strict saved format only. LF/CRLF,
  blank-terminated nonempty data blocks, fields data/event/id/retry only;
  preserve ordered joined data lines, comments ignored. No ID/retry state
  carried across blocks, no implicit empty event handling, no reconnection.
  64 KiB source, 2048 lines, 4096 bytes/line, 256 events.
- `http.decode_saved_chunked_body`: one canonical Base64 byte string
  containing strict hexadecimal length/CRLF/data/CRLF chunks, terminal zero
  then blank CRLF. No extensions or trailers, no transport parsing. Caps
  144 KiB wire, 128 KiB decoded body, 256 chunks. Returns canonical Base64
  body and counts.
- `http.choose_saved_language_offer`: choose among explicit unique offered
  tags using the existing lowercase/basic weighted range parser. Longest
  matching range controls each offer (prefix must end on subtag boundary);
  highest positive q, then specificity, then original offer index wins.
  Absent Accept-Language treats all equally. No locale registry or negotiation
  request. Max 64 offers.
- `html.project_table_header_associations`: for explicit saved table index,
  TD order and authored headers attribute only. Match each literal ID to a
  unique TH inside the same table, preserving reference order. Outputs
  ordinal, presence, and normalized text labels. No inference from scope,
  geometry, display layout or assistive technology. Bounded to 256 KiB input,
  256 cells, 32 references per cell and 64 KiB label bytes.

Malformed profile inputs, cap violations and cancellation refuse without
partial results.
