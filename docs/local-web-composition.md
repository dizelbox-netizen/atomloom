# Local request and saved document composition

Six pure operations over explicitly supplied data. No request sending,
navigation, loading media, rendering, credentials, or service/policy
inference. Selected target, body and text values may be private.

- `openapi.prepare_local_request_record` prepares only {method,target} under
  one explicit exact reviewed local template. Path scalars must survive the
  existing strict unreserved-segment builder and typed OpenAPI path binder;
  query values must survive the explicit typed query preparation profile.
  No origin, redirects, headers or sending; maximum 8192-byte target.
- `openapi.bind_saved_json_request_body` uses the existing strict inline
  closed scalar request-rule compiler and admits only exact JSON-decoded
  declared scalar properties including signed int64. Duplicate keys, unknown
  fields, missing required keys, wrong kinds and repaired string values
  refuse. 128 KiB saved JSON. No schema expansion or handler invocation.
- `html.project_svg_viewbox_records` projects authored inline SVG viewBox
  attributes and optional aria labels. Narrow whitespace-separated canonical
  four-int64 profile; width and height positive. No comma/fraction coercion,
  coordinate transforms, rendering, or SVG execution. 128 records.
- `html.project_media_track_records` projects direct authored TRACK children
  of saved AUDIO/VIDEO, literal source, known explicit kind, optional language
  and label, and authored default flag. No fetching captions, validating
  language tag semantics, selecting a playback track, or opening URLs.
  256 records, 2048 bytes/source and 64 KiB raw selected data. HTML source
  profiles use the existing bounded parser and 256 KiB source cap.
- `xml.project_repeated_child_values` returns one ordered array of immediate
  matching leaf text values per expanded parent, including empty arrays and
  explicitly empty values. A selected nonleaf refuses. Inherited XML caps,
  256 parents, 512 matched children total and 64 KiB raw selected text.
- `http.project_saved_robots_directives` converts an explicit narrow saved
  comma-list of unscoped indexing directives to six flags. None expands to
  noindex/nofollow; all introduces no negatives and overrides none. Unknown or
  scoped directives refuse. 16 field lines, 4096 bytes, 64 tokens. Not a
  crawler decision, authorization, retrieval, or enforcement.

Malformed profile inputs, caps and cancellation yield no partial output.
