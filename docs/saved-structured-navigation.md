# Saved structured navigation

Six pure operations on explicit stored inputs. No request, browser, filesystem,
credential processing or policy inference. Selected textual document data is
literal caller content.

- `html.project_jsonld_breadcrumb_paths`: bounded inert inline JSON-LD
  object, top-level array, or root @graph; find exact literal BreadcrumbList
  type and its ListItem array. Positions must fill 1..N uniquely; output
  sorted names and optional literal item strings. No type expansion, object
  references, URL/context resolution or browsing. Max 64 lists, 64 items/list,
  256 total and 64 KiB raw selected text.
- `html.project_abbreviation_records`: saved ABBR text in parsed preorder
  with authored title/null and one-based ordinal, preserving duplicates and
  explicit empty titles. No inference of expansion or accessibility.
  Caps 256 rows, 1024 bytes/title and 64 KiB selected strings. Both HTML
  transforms inherit the bounded parser, 256 KiB input.
- `xml.project_linked_attribute_reference_edges`: selected expanded element,
  ID attribute and separate XML-space-separated reference attribute. IDs must
  be present, unique and nonempty. Return one-based node/ref ordinals and
  target ordinal/null (missing), preserving repeated links and self links.
  No emitted IDs, implied official XML ID typing, cycle inference or fetch.
  256 nodes, 64 references/node, 1024 total, max 256 bytes per token.
- `openapi.compile_saved_response_header_rules`: exact explicit saved local
  response selector under existing declaration parsing; headers with inline
  string, boolean, or explicit int64 schema only, and authored required flag.
  Unknown schema keywords, references, unsupported header options refuse.
  Returns sorted names/kinds, not header values.
- `http.audit_saved_response_status_sequence`: explicit ordered 100–599
  observations, informational followed by at most one terminal (101 or
  200–599). Reject observations after terminal. Distinguishes partial sequence,
  protocol switch and terminal status; max 64 status integers. No wire or
  transport behavior inference.
- `http.project_saved_forwarded_shape`: narrow saved Forwarded list of for,
  by, host, proto parameters; parse token or quoted value grammar but return
  presence flags only, never addresses, parameter values or trust decisions.
  Unknown or duplicate parameters refuse. Max 16 field lines, 4096 aggregate
  bytes, 64 elements in order. No proxy lookup or live networking.

Malformed input, cap and cancellation outcomes refuse without partial output.
