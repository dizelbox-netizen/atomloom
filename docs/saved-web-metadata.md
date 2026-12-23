# Saved document and response metadata

Six pure transforms over caller-provided saved HTML, XML, headers and OpenAPI
JSON. No fetch, browser actions, authentication, policy installation or
provenance claim. Selected hrefs and XML text are explicit caller data.

- `html.project_open_graph_images`: direct parsed-head meta properties
  `og:image` and `og:image:url` start ordered records. The next recognized
  width/height/alt/type attaches to the current root, with absence null;
  duplicate associated property or orphan property refuses. No og namespace
  inference, URL resolution or image checking. Max 64 images and 64 KiB
  aggregate selected target/alt bytes.
- `html.project_head_icon_candidates`: explicit direct head icon,
  apple-touch-icon and mask-icon relation, literal href, normalized declared
  MIME type/null and exact positive dimensions (or standalone any). No CSS,
  actual icon dimensions, selection, or retrieval. Max 64 records, 32 sizes
  each, 64 KiB target bytes.
- `html.project_authored_refresh_metadata`: records for direct authored head
  refresh, strict unsigned seconds with optional unquoted `;url=...`, 32
  max. Returns declared target or null and never follows it. All three HTML
  transforms share the bounded 256 KiB saved HTML profile.
- `http.decode_saved_hsts_directives`: narrow explicit single HSTS field
  with required max-age exact unsigned int64, optional bare includeSubDomains
  and preload tokens. Unknown, repeated, malformed, quoted or trailing
  empty directives refuse. 1024 bytes. No transport or browser protection
  inference and no preload-list claim.
- `xml.join_leaf_text_by_sibling_key`: exact expanded-name parent/key/value
  selectors. Require one direct leaf key and one direct leaf value in every
  matched parent, unique nonempty keys, and preserve preorder. Empty value is
  retained. Existing strict XML limits plus 256 rows, 512-byte keys, 8192-byte
  values, 64 KiB selected text.
- `openapi.audit_declared_required_response_headers`: compare one exact
  declared literal response-status selector with caller-provided name-only
  inventory, case-insensitive ASCII. Returns counts of required, present,
  missing, optional present, and unlisted; identical observed names coalesce.
  No values, wire validation, fallback, or request. Inherits strict
  declaration caps; at most 256 observed names.

Malformed, cap and cancellation outcomes refuse with no partial result.
