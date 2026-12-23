# Canonical saved business interchange writers

Pure serializers complementary to saved-business decoders, supplied structured
data only. No connection to trading, payment, directory or biological systems;
no database changes, file writes or network. Closed objects, printable ASCII
literal data, LF where used, ≤256 KiB serialized text, JSON output ≤1 MiB,
whole refusal/cancellation.

* `file.encode_edifact_segments(document)`: exact decoder object
  `{component,element,decimal,release,terminator,segments}`; distinct
  punctuation characters, decimal dot/comma. Ordered segments
  `{tag,elements:[[component,...],...]}`; uppercase alphanumeric 3-char tags,
  nonempty component arrays, printable ASCII values. Emits UNA and escapes
  separators/decimal/release with release character, preserves empty components.
  ≤4096 segments/16384 cells. No EDI transaction intent or schema validation.
* `file.encode_x12_interchange(document)`: exact decoder object
  `{element,repetition,component,terminator,segments}`; distinct punctuation,
  ordered literal segment fields, one ISA/IEA envelope, exact fixed-width ISA
  version 00501, repetition/component positions checked. No implicit escaping,
  reject element/terminator injected in fields; ≤4096 segments/16384 fields.
  No business-message or control-number semantic validation.
* `file.encode_qif_bank_records(records)`: exact decoder rows
  `{ordinal,date,amount_minor,payee?,memo?,reference?,category?,cleared?}`.
  Ordinal equals zero-based row position, ISO Gregorian date, signed int64
  minor units serialized with exactly two decimal digits including MinInt64.
  Optional text ≤4096 chars, cleared empty/*/X/R. ≤4096 records. Bank file
  format only, no transactions initiated or account access.
* `file.encode_ldif_records(records)`: ordered `{dn,attributes:[{name,value}]}`,
  value literal safe printable ASCII or closed `{bytes_base64}` canonical
  padded Base64. Nonempty DN, ASCII attribute name, repeat/order preserved.
  No URL values, change/control/version attributes or directory operations.
  Canonical LF version 1, no line folding, ≤16384 chars per line/1024 records/
  8192 attributes.
* `file.encode_fasta_records(records)`: ordered
  `{id,description,sequence}` exactly the decoder's literal rows, uppercase
  and lowercase letters plus '.', '-', '*'; nonempty id/sequence, header
  ≤4096 chars, no leading description space or embedded newlines.
  Single sequence line, ≤1024 records.
* `file.encode_fastq_records(records)`: same plus `quality`, same byte count
  as sequence and printable ASCII 33..126, canonical '+' line. No sequence
  generation, modification, biological interpretation or quality score inference.

Editable EDIFACT/LDIF formulas and independent exact-byte/refusal/roundtrip
checker under `examples/saved-business-write`.
