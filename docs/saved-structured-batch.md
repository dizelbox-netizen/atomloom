# Saved structured scientific and document data

Pure supplied data, no network, file access, rendering, computation from
models, session establishment, or execution. Raw input/output ≤256 KiB, JSON
output ≤1 MiB. Whole refusal, cancellation checks. LF/CRLF UTF-8 text profile
(no NUL/control except tab/newline, no replacement character).

* `file.decode_binary_plist_value(bytes_base64)` /
  `file.encode_binary_plist_value(value)`: Apple bplist00 bounded subset,
  strict canonical padded Base64, fixed trailer with valid offset/ref sizes,
  ≤4096 objects, contiguous nonoverlapping object extents, reachable
  acyclic graph, max32 depth and 8192 expanded nodes/bounded expansion.
  Tagged object `{kind,value}`: null, bool, int (signed int64; smaller encoded
  widths unsigned), string (ASCII or UTF-16BE), data (Base64), array (tagged
  members), dict (ordered `[{key,value}]` with unique literal string keys).
  No float/date/UID/set, padding or unreachable objects. Writer emits a
  deterministic four-byte offset/ref width and 8-byte integers; shared
  references may become separate values. UTF-16 malformed surrogates and
  U+FFFD refused.
* `file.decode_bibtex_entries(text)`: restricted citation entries
  `@type{key, field={balanced literal value}, other="literal"}`, comments
  outside values, nested braces ≤32, case-folded ASCII type/field identifiers,
  exact keys and field values, unique citation keys and fields, ≤4096 entries
  /16384 fields. No macros, string declarations, preambles, concatenation,
  backslash commands or TeX evaluation. Returns ordered
  `[{type,key,fields:[{name,value}]}]`.
* `file.decode_dxf_pairs(text)`: saved ASCII-style DXF line-pair inventory,
  canonical decimal group codes 0..1071 (edge code-line whitespace ignored),
  literal value lines, balanced SECTION/ENDSEC with final EOF; ≤16384 pairs.
  Returns `[{code,value}]`, not CAD geometry, schema or rendering validation.
* `file.decode_touchstone_s2p(text)`: Touchstone 1.x restricted explicit
  option line `# GHz S RI R 50` (HZ/KHZ/MHZ/GHZ, S, RI/MA/DB, R, decimal
  reference lexeme), ! comments, nine decimal tokens per two-port row,
  continued lines allowed. Returns `{unit,parameter,format,reference_ohms,
  rows:[{frequency,s11,s21,s12,s22}]}`, pairs of literal decimal strings,
  standard two-port column order S11,S21,S12,S22, ≤4096 rows. No unit
  conversion, positivity/physical validation or model execution.
* `file.decode_sdp_session(text)`: saved SDP v=0 with literal o/s/t required,
  no duplicate v/o/s, field-letter subset, ordered session fields and media
  sections beginning with m= containing at least four tokens. Returns
  `{session:[{field,value}],media:[{description,fields:[{field,value}]}]}`,
  ≤16384 lines/4096 media, no address/codec validation, negotiation or
  network requests.

Editable bplist and BibTeX formulas plus independent both-DSL checker under
`examples/saved-structured-audit`.
