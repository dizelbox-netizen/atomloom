# Controlled saved-format serializers

Six deterministic pure serializers of caller-supplied records. They do not
write files, navigate playlists, resolve library entries, execute translations,
or train models. Input fields are closed and typed; text uses LF, output ≤256
KiB raw text or decoded MARC bytes, ≤4096 rows, ≤16384 RIS fields/sparse
features/ARFF cells/MARC entries. Cancellation and full validation refuse
without partial output. Strings are valid UTF-8 excluding NUL and U+FFFD;
single-line values refuse newline/other C0 controls except tab.

* `file.encode_ris_records(records)`: each row `{type,fields:[{tag,value}]}`,
  type exactly four uppercase letters, two uppercase alphanumeric tag excluding
  TY/ER, order and duplicate tags preserved. Produces explicit TY/ER lines.
* `file.encode_libsvm_sparse_rows(rows)`: `[{label,features:[{index,value}]}]`,
  literal decimal strings (≤128 chars, no float coercion), ascending positive
  int64 indexes without duplicates; no sparse expansion.
* `file.encode_arff_dense_records(dataset)`: `{relation,attributes,rows}`,
  ordered attributes `[{name,kind,values}]`, kind numeric or nominal, nominal
  unique identifier choices, numeric empty choice list; rows have exactly
  attribute names, decimal/nominal strings or null. Max256 attributes/choices.
  Canonical dense unquoted ARFF; no sparse/string/date profile.
* `file.encode_gettext_singular_catalog(records)`: `[{context,id,translation}]`
  strings, unique context+nonempty id; encodes JSON-compatible quoted strings,
  including escaped newline. Context optional by using empty string; no
  plural/header/flags/format evaluation. Go JSON escaping is deterministic.
* `file.encode_marc21_records(records)`: `[{leader,fields:[{tag,data_base64}]}]`
  (may also supply the decoded offset and length together; verified against
  derived values). Exactly 24 printable ASCII leader bytes and 4500 map,
  decimal placeholders or existing lengths; recomputes record length & base
  address, fixed-width directory positions/field lengths, exact field/record
  separators. Each field data canonical padded Base64 ≤9998 decoded bytes,
  no embedded record/field separators. Record ≤99999 bytes. Returns canonical
  Base64; no character or catalog semantic validation.
* `file.encode_pls_playlist(records)`: ordered 1-based contiguous index,
  nonempty file string, optional title and length int64 ≥−1. Writes numbered
  fields and count/version; file values are merely literal strings.

These complement the corresponding saved-format decoder profiles (MARC can
consume the decoder's full records including checked offset/length).
Editable examples and independent exact-byte/refusal checker under
`examples/saved-bibliographic-write`.
