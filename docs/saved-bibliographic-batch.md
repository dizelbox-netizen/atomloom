# Saved bibliographic and analytical interchange formats

These pure operations inspect only caller-provided input. No files, paths, links,
services, translations, models or training actions are opened/executed. All use
bounded 256 KiB decoded inputs, ≤1 MiB JSON output, whole-request refusal and
cancellation checks. Text profiles accept UTF-8 LF or CRLF, reject malformed
UTF-8 and replacement characters; ASCII syntax and literal values are distinct.
Maximum 4096 records, 32768 text lines, 16384 RIS fields/LIBSVM features/ARFF
cells/MARC directory entries (per request). No format auto-detection.

* `file.decode_ris_records(text)`: ordered RIS `TY  - XXXX` to `ER  - `
  records, with four uppercase type letters and two uppercase alphanumeric
  field tags. Exact space after separator, single-line fields only. Returns
  `[{type,fields:[{tag,value}]}]`; repeats/order preserved, no inferred schema,
  no multiline continuation.
* `file.decode_libsvm_sparse_rows(text)`: ordinary label then ascending,
  unique positive int64 index and decimal token `index:value` columns. Returns
  `[{label,features:[{index,value}]}]`; decimal lexemes preserved (max128
  characters), no float coercion, sparse expansion, qid/comments or inference.
* `file.decode_arff_dense_records(text)`: restricted unquoted relation and
  attribute names, numeric/real decimal tokens or explicit nominal choices,
  max256 attributes/choices, case-insensitive directives, whole-line percent
  comments, comma-separated dense rows and `?` missing. Returns
  `{relation,attributes:[{name,kind,values}],rows:[{attribute:value}]}`.
  Literal numeric strings, null missing, no string/date/sparse/quoted fields.
* `file.decode_gettext_singular_catalog(text)`: nonempty unique singular
  msgid per optional nonempty msgctxt, followed by msgstr; one JSON-quoted
  string per line (literal Unicode and JSON escapes), blank lines and simple
  comments between entries. Returns `[{context,id,translation}]`. Rejects
  PO headers, multiline strings, plurals, flags, previous/obsolete entries,
  replacement characters and NUL. No translation evaluation.
* `file.decode_marc21_directory(bytes_base64)`: strict canonical padded
  Base64, concatenated ISO2709 MARC21 records with printable 24-byte leader,
  fixed 4500 directory map, decimal offsets and lengths, contiguous ordered
  fields and exact 0x1e/0x1d terminators. Returns
  `[{leader,fields:[{tag,offset,length,data_base64}]}]`.
  Offset relative to base address; length includes field terminator;
  data excludes it. Binary data preserved, no character/subfield or MARC
  catalog semantic validation.
* `file.decode_pls_playlist(text)`: restricted PLS v2 `[playlist]`,
  NumberOfEntries and Version=2, contiguous 1-based FileN with optional
  TitleN and LengthN (canonical signed int64, ≥−1 seconds). ASCII key names
  case-insensitive, file/title literals, duplicates/unknown keys refused.
  Returns `[{index,file,title?,length?}]` sorted by index; no links opened.

See editable RIS and ARFF formulas and independent both-DSL checker in
`examples/saved-bibliographic-audit`.
