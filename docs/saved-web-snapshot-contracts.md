# Saved web snapshot contracts

Six pure data operations over explicitly supplied synthetic or saved input; no
requests, credentials, routing, browser use or deployment inference. Output
path/query, headings and hrefs deliberately reflect selected source data.

- `html.project_heading_link_sections`: one ordered record per authored
  heading, grouping subsequent parsed anchors until the next heading and
  preserving unmodified hrefs and normalized labels. Ignore pre-heading
  links, inert and head subtrees. No layout, URL or routing inference.
  Caps 128 headings, 512 links and 64 KiB selected text under 256 KiB HTML.
- `xml.compare_keyed_attribute_observations`: compare exact XML expanded
  element/name selections by required unique nonempty key attribute.
  Count before/after-only keys and equal, changed, appeared, disappeared,
  or missing-both target attributes. Empty string is present. No key or value
  output, identity assertion or deletion. Caps 256 observations per side,
  512-byte key, 64 KiB raw indexed bytes under existing XML limits.
- `openapi.compare_scalar_query_contracts`: compare explicit normalized
  closed query schemas of {name,kind,required}, with literal unique names and
  kinds string/int64/bool. Directional admissibility also preserves exact
  values/types; optional to required, removing declared names, or kind
  changes break the relevant direction. At most 128 declarations per side.
  Not a server/schema compatibility guarantee.
- `http.decode_saved_origin_request_line`: strict one-line supplied profile
  of common non-CONNECT methods, HTTP/1.0 or HTTP/1.1 and an origin-form
  printable ASCII target with complete percent escapes. Return literal path
  and query split on first question mark, with presence flag. Refuse absolute
  URLs, network-path references, whitespace/control, fragments and backslash.
  8192 bytes. Not a framing parser or router.
- `http.decode_saved_header_occurrences`: standalone CRLF-delimited header
  field block terminated with one blank line, no start line or body. Returns
  lowercase names and occurrence counts in first-seen order; never values.
  Reject whitespace before colon, unsupported field bytes and folding.
  Caps 16 KiB, 128 lines, 2048 bytes/line.
- `openapi.project_response_header_matrix`: one exact declared operation,
  sorted response selectors (100–599, 1XX–5XX, default), sorted known header
  names with required flags, including empty lists. No response/header
  references, descriptions, schemas or values. Max 64 response selectors
  and 256 header declarations.

Malformed profiles, hard caps and cancellation refuse without partial output.
