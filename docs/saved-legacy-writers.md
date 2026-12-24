# Legacy spreadsheet, literal text, sparse records and font tables

Pure caller-supplied values/bytes, no file writes, execution, spreadsheet
formula evaluation, firmware/device programming, font rendering or external
actions. Raw/text ≤256 KiB, JSON ≤1 MiB, whole rejection/cancellation.

* `worksheet.encode_dbf_records(fields,records,updated_date)`: strict dBase III
  C/N/L/D fixed-width fields, explicit Gregorian header date 1900..2155,
  unique case-insensitive ASCII names ≤10 bytes, width/decimal constraints,
  optional exact offset pins from schema. Ordered decoder rows
  `{ordinal,deleted,values}`, exact columns, ASCII char no trailing spaces,
  int64 numeric or exact `{minor,scale}` decimal, null numeric/date/logical,
  bool logical, ISO date. Canonical padding, signed extremes, deletion flag
  byte and EOF, 128 fields/4096 records/65536 cells. No record updates on disk.
* `worksheet.encode_sylk_cells(records)`: existing decoded cells
  `{row,column,value}`, row1..1048576/column1..16384, unique coordinates,
  literal string with doubled quotes, bool or signed int64, ≤1024 cells.
  Canonical ID;P and E, no formula expressions, links or active execution.
* `file.encode_rtf_plain(text)`: minimal literal RTF1 ANSI wrapper,
  printable ASCII, escaped braces/backslash, LF/tab controls, UTF-16 signed
  code-unit `\uN?` (surrogate pairs for non-BMP). Rejects malformed UTF-8,
  replacement and unsupported control characters. No styles/objects/fields
  or commands derived from text.
* `file.encode_motorola_srec_segments(document)`: sorted nonadjacent maximal
  sparse byte segments `{address,bytes,data_base64}` and literal entry_address
  (uint32); canonical smallest 2/3/4-byte address width, S1/S2/S3 data ≤64
  bytes per record, count S5 and S9/S8/S7 termination with ones' complement
  checksums. ≤65536 bytes/4096 segments/8192 lines. No interpretation of
  bytes or device programming.
* `file.decode_sfnt_table_payloads(bytes_base64)` /
  `file.encode_sfnt_table_payloads(font)`: classic SFNT TrueType/OpenType
  table container, existing directory validator plus exact sorted unique
  tags, contiguous aligned table extents, checksums and whole-font checksum
  if head present. `{format,tables:[{tag,data_base64}]}` ≤128 tables.
  Reader returns head checksumAdjustment zeroed; writer requires zero
  placeholder and recomputes whole checksum adjustment, canonical sorted
  table layout and padding. No semantic font validity or rendering.

Editable literal RTF and SFNT formulas with independent struct/checksum
oracle under `examples/saved-legacy-writers`.
