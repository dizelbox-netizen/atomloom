# Saved RDF triples, extended playlists and WOFF1 table interchange

Pure supplied inputs only. No RDF inference, URL resolution, playlist
navigation, font instantiation, rendering or file access. Input and raw
output ≤256 KiB, JSON output ≤1 MiB, whole-request refusal, cancellation.

* `file.decode_ntriples_records(text)` / `file.encode_ntriples_records(records)`:
  restricted RDF N-Triples, ordered rows
  `{subject,predicate,object}` with term objects `{kind,value}`. IRI term
  absolute-scheme literal, no IRI escaping, forbidden delimiter/control
  characters; blank node ASCII letter-led label (letters/digits/_/-).
  Subject IRI/blank, predicate IRI, object IRI/blank/literal. Literal quoted,
  common JSON-compatible N-Triples escapes including non-surrogate four-digit
  Unicode, optional language tag or datatype IRI (not both). Whitespace
  required between terms and final dot; whole-line and trailing comments.
  Max8192 triples; duplicates/order preserved. No prefix expansion or graph
  validation, no U+FFFD, NUL or escaped surrogate pairs.
* `file.decode_extended_m3u_playlist(text)` /
  `file.encode_extended_m3u_playlist(records)`: restricted `#EXTM3U`,
  each `#EXTINF:duration,title` followed by nonempty literal location (no
  edge whitespace or # directive). Duration canonical int64 ≥−1 seconds;
  title may contain commas. Output ordered rows
  `{duration_seconds,title,location}`, ≤4096. No HLS directives, ordinary
  bare M3U entries, attributes, or URI checking. Writer emits LF.
* `file.decode_woff1_tables(bytes_base64)` /
  `file.encode_woff1_tables(font)`: restricted saved WOFF1 (wOFF header,
  TrueType/OpenType/true flavors; no metadata/private blocks), ≤256 tables,
  ASCII tag, case-sensitive unique ordered tags, aligned disjoint contiguous
  table extents and zero padding, exact total SFNT size, original table
  length and 32-bit checksums (head checksumAdjustment treated as zero).
  Reader accepts uncompressed or single zlib stream with exact expanded length
  and no trailing bytes, bounded aggregate reconstruction. Output
  `{flavor,major,minor,tables:[{tag,data_base64}]}`; opaque table payloads,
  no full SFNT or font semantic validation. Writer sorts tags, computes
  checksums and writes deterministic uncompressed WOFF1, canonical Base64.

Text profiles LF/CRLF, valid UTF-8, no U+FFFD; editable RDF/WOFF formulas and
independent exact-byte/refusal checker in `examples/saved-rdf-font-audit`.
