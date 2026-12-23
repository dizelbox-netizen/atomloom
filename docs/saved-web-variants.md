# Saved web declarations and available variants

All operations are pure: no requests, code execution, form submission,
credential reading, deployment, or runtime policy inference. Selected text,
source URLs and code are deliberately caller data; share them only with the
authorized audience.

- `html.project_figure_records(html)` gives preorder saved figures with
  optional authored direct caption, single direct IMG's literal src/alt
  and an image-present flag. Nested figures are separate; duplicate direct
  caption/image refuses; no URL resolution or image loading. Bound 128
  figures, 4096 bytes/image field and 128 KiB aggregate raw selected text.
- `html.extract_marked_code_blocks(html,class)` projects direct PRE/CODE
  elements with an exact parsed class token. Copies decoded text-node bytes
  preserving whitespace, omits inert subtrees and markup, never evaluates
  code. Caps 64 records, 8192 bytes/block, 64 KiB text. HTML operations use
  the existing bounded tolerant parser with 256 KiB input.
- `xml.project_qualified_attribute_tokens(text,element,attribute)` splits
  selected expanded-name attribute text on XML whitespace for each exact
  expanded element. Occurrence order, repetition and presence retained.
  Inherits strict parser and adds 256 rows, 64 tokens/row, 256 bytes/token
  and 64 KiB raw token output.
- `http.choose_saved_representation_variant(accept,accept_encoding,variants)`
  takes at most 16 actually available closed media/coding pairs. Use existing
  strict scores for each pair, require both positive and choose highest
  product of integer thousandths, ties in caller order. Return only selected
  flag, candidate ordinal (zero-based) and scores. No independently chosen
  impossible pair, compression, or claim of full HTTP negotiation.
- `http.decode_cors_metadata_shape(allow_origin,allow_credentials)` classifies
  absent, wildcard, literal null or narrow HTTP(S) origin declarations and
  explicit true credentials metadata. Flags wildcard+credentials pairing;
  no declaration content echoed, no runtime cross-origin permission or
  browser behavior inferred. Duplicated fields, path/query/fragment/userinfo
  in origins, and unsupported credentials declarations refuse.
- `openapi.project_declared_form_fields(text,method,path)` projects sorted
  names, kinds and required flags from one directly declared closed
  form-urlencoded request-body object in saved local OpenAPI JSON. Supports
  string, boolean and explicit int64 declarations only; no references,
  encodings, defaults or constraints ignored. At most 64 fields. Does not
  read posted values, validate credentials or submit anything.

Invalid/cap/cancel outcomes refuse without partial records.
