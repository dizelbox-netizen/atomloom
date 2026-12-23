# Saved discovery and syndication audits

These pure formulas compare caller-provided metadata. They operate on exact
literal document, listing, or item keys (nonempty valid UTF-8, at most 1024
bytes, no Unicode control or U+FFFD, no normalization). They never echo keys,
headers, URLs or item content. No retrieval, navigation, authentication,
capture provenance, publication status, or completeness is inferred.

- `sitemap.audit_saved_topology(root:string, documents:records) -> object`:
  each closed row is `{document:string,children:array}`. Treat keys as a
  directed branching graph, not parsed URLs. Count unique reachable documents,
  detached documents and distinct unresolved keys (including a missing root);
  report `root_present` and `reachable_cycle`. A diamond is not a cycle.
  Detached loops aren't represented as reachable. Reject duplicate documents or
  repeated child declarations in one parent. At most 512 declared edges.
- `sitemap.compare_observed_lastmod(before:records,after:records) -> object`:
  each row is `{location:string,lastmod:int64|null}`. Ticks and their units
  come from the caller. Reject duplicate locations within a side. Count
  before-only, after-only, unchanged, advanced, regressed, and unknown (matched
  location with at least one null). Absence is not deletion.
- `feed.audit_page_overlap(before:array,after:array) -> object`: ordered arrays
  of exact unique item keys. Count shared keys, longest equal suffix-before /
  prefix-after boundary, and shared keys outside that boundary; `disjoint`
  denotes zero shared keys, including empty inputs. Reject duplicate keys
  within one page. No expected stride or gap inference.
- `feed.audit_guid_link_bindings(rows:records) -> object`: rows
  `{guid:string,link:string}`. Count distinct GUIDs/links, GUIDs linked to
  multiple distinct links, links linked to multiple distinct GUIDs, and repeat
  observations of existing pairs. Concurrent/reordered observations do not
  imply chronological reassignment and no entity merge occurs.
- `feed.audit_enclosure_metadata(rows:records) -> object`: prealigned rows
  `{declared_bytes:int64|null,observed_bytes:int64|null,declared_media:string|null,observed_media:string|null}`.
  Byte counts must be nonnegative. Strict single concrete media declarations
  use existing Content-Type parsing; compare type/subtype only. Count matched,
  mismatched, and unknown independently for bytes and media. Null is unknown;
  no byte equality, payload sniffing, or item binding is proved.
- `feed.audit_timestamp_order(rows:records,earliest:int64,latest:int64) -> object`:
  rows `{timestamp:string|null}`. Accept exact UTC whole-second
  `YYYY-MM-DDTHH:MM:SSZ` only, compared to inclusive caller unix-second
  bounds. Count omitted, malformed, earlier, later, within, and descending
  transitions between consecutive valid rows. Missing/malformed resets
  adjacency. Unsupported date formats are malformed in this narrow profile.

Record/array caps are 256 per input; records are closed. Wrong shapes,
ambiguous identities (where uniqueness is required), hard caps, and cancellation
refuse the full result. A malformed bounded timestamp is a report classification,
not a batch refusal. Unsupported strings and numbers are never partially read
as valid declarations.
