# Saved publication metadata

Six pure transforms for explicitly retained data. No requests, execution,
credentials, file writes, download/saving, schema-context resolution, routing
or provenance inference. Values selected from source remain caller data.

- `html.project_jsonld_named_properties`: parse bounded saved inline
  JSON-LD blocks with strict exact-val JSON (no network context). Select
  literal @type from root object, top-level array or root @graph array, and
  return explicit scalar fields (missing/null → null). No recursive linked
  data expansion, compound values refuse. Caps 256 candidate nodes,
  32 output fields, 8192 bytes/string and 128 KiB result.
- `html.project_authored_download_links`: collect authored HTML anchors
  with a download attribute in parsed order. Report exact href and authored
  suggested filename (possibly empty). Never treat these as safe URLs or
  file paths. Caps 128 links, 2048 bytes/href, 512/name and 64 KiB raw
  selected text. Both HTML operations use a bounded 256 KiB parser.
- `http.compare_saved_media_parameters`: compare two single strict saved
  Content-Type declarations, normalized type and casefolded parameter names.
  Parameter values compare as exact decoded strings. Only category counts
  and whole-declaration agreement are output, no values.
- `http.audit_saved_method_status_body`: classify caller-counted HTTP body
  bytes under HEAD, informational statuses, 204/205/304, and successful
  CONNECT (not tunnel data). For ordinary admitted methods/statuses nonnegative
  counts are permitted. No framing, payload equality, or transport inspection.
- `openapi.project_declared_operation_links`: selected exact local operation
  and literal response selector, up to 64 plain link declarations with
  operationId only (description allowed). Resolve to an already declared
  same-document operation's method/path; reject unresolved IDs, references,
  expressions, requestBody, server overrides or parameters. Returns
  metadata, not runnable links or permission.
- `feed.normalize_enclosure_declarations`: closed records {id,length,media},
  literal unique IDs, nullable exact unsigned decimal string length and
  nullable single concrete saved media type. Preserve original order, return
  exact int64 byte count and normalized type/subtype without parameters.
  Max 256 declarations. No fetch, payload test, or association inference.

Caps, malformed declarations, and cancellation refuse without partial results.
