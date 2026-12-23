# Saved sparse matrices, binary catalogs and archive records

Pure supplied-data parsers/writers. No file or network access, archive
extraction, translation execution or matrix computation. Decoded raw input
and output ≤256 KiB; JSON output ≤1 MiB; whole refusal, cancellation. No
semantic provenance, authenticity, or content safety claim.

* `file.decode_matrix_market_integer_coordinates(text)` /
  `file.encode_matrix_market_integer_coordinates(matrix)`: narrow Matrix
  Market coordinate integer general profile, unquoted ASCII banner (case
  insensitive), comments/blank lines, then exact row/column/count and triplets.
  Object `{rows,columns,entries:[{row,column,value}]}` signed int64,
  positive dimensions, 1-based in-bounds coordinates; count exactly matches,
  ≤16384 entries. Original order, duplicates and explicit zeros preserved.
  No dense allocation, summing, symmetry expansion or numeric coercion.
  Writer emits canonical decimal LF form; reader accepts LF/CRLF.
* `file.decode_gnu_mo_catalog(bytes_base64)` /
  `file.encode_gnu_mo_catalog(catalog)`: narrow GNU MO revision 0, no hash
  table, standard adjacent descriptor tables immediately after header, little
  or big endian. UTF-8 strings, no embedded NUL or replacement character,
  exact terminated disjoint string extents covering payload (no padding).
  Object `{endian,entries:[{id,translation}]}`, ≤4096 unique ids; includes
  an optional empty id metadata string, preserves literal context separator
  if supplied, no plural strings. Reader requires ascending bytewise ids;
  writer sorts ids and emits canonical packed strings. No locale, charset
  detection or lookup.
* `file.decode_warc_records(bytes_base64)` /
  `file.encode_warc_records(records)`: saved WARC/1.0 or 1.1, canonical
  padded Base64, exact CRLF framing and trailing record separators, header
  section ≤65536 bytes excluding final CRLFCRLF, ≤128 headers per record,
  ≤16384 total, ≤4096 records. Object rows
  `{version,headers:[{name,value}],body_base64}`: header names ASCII
  alphanumeric/hyphen, values valid UTF-8 single-line nonempty no edge ASCII
  spaces, max8192 bytes, case-insensitive unique names. Requires WARC-Type,
  WARC-Record-ID, WARC-Date and Content-Length (canonical nonnegative decimal
  matching body bytes); these headers otherwise literal, no validation of URI,
  date or type semantics. Body opaque, boundary-like bytes allowed, no
  decompression or HTTP replay. Writer verifies explicit length and preserves
  original header order/spelling; no auto-correction.

Editable formulas and both-DSL independent checker in
`examples/saved-interop-audit`.
