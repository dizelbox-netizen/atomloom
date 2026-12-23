# Saved-document inspection profiles

These six pure atoms examine only caller-supplied values, not file paths or
live documents. They never extract, execute macros, follow links, write,
or infer provenance. Binary input is canonical standard Base64, decoded
cap 256 KiB; all outputs have a compact 1 MiB cap. Refusals return no partial
result. Cancellation is checked between bounded work units.

* `archive.ar_member_manifest@1.0.0(data:string) -> records`: narrow System V
  ar regular-file profile, global magic, exact 60-byte member header and
  odd-size newline padding; ordinary ASCII basename only, unique names,
  numeric header metadata, ordinary file mode, no GNU/BSD long-name or symbol
  members, thin archive, special files or trailing bytes. Returns path,
  kind=file, bytes and computed SHA-256 in original member order, at most
  1,024 members. No extraction or archive safety certification.
* `archive.group_identical_content@1.0.0(manifest:records) -> records`:
  up to 1,024 closed {path,kind,bytes,sha256} claims from supplied manifests.
  Nonempty literal UTF-8 paths up to 1,024 bytes with no U+FFFD, unique
  paths; directory rows require zero bytes and null digest and are ignored.
  File rows require nonnegative signed byte count and lowercase full SHA-256.
  Contradictory sizes for a digest refuse. Return only repeated digest
  groups with digest, bytes, sorted literal paths, count, ordered by digest.
  Claims are not independently verified. Duplicate digest/size is not proof
  of file identity or permission to delete.
* `encoding.utf32_decode@1.0.0(data:string) -> string`: BOM required,
  either endian, complete four-byte Unicode scalar units, reject invalid
  surrogate or >U+10FFFF. BOM removed only at start. Valid embedded scalars
  (including real U+FFFD and NUL) retained. No charset guessing.
* `encoding.inspect_text_bytes@1.0.0(data:string) -> object`: raw byte
  count, leading BOM signature (UTF8/16/32 or none, longest first), strict
  UTF8 validity, NUL byte count, byte-level CRLF/CR/LF counts without
  double counting. A BOM signature or valid UTF8 is not proof of encoding;
  newline counts for UTF16/32 are raw-byte observations, not decoded lines.
* `worksheet.inspect_dbf_schema@1.0.0(data:string) -> object`: strict
  classic dBASE III version 0x03 header, 32-byte field descriptors and 0x0D
  terminator, record count/header width/record width geometry (optional
  terminal 0x1A), case-insensitive unique ASCII field names, C/N/L/D fields
  with bounded widths and decimals; at most 128 fields. Returns ordered field
  descriptors with type,width,decimals and computed byte offset plus
  declared record count, header bytes and record bytes. Does not decode or
  validate record contents, timestamps, codepage, flags, or external memo.
* `worksheet.decode_sylk_cells@1.0.0(text:string) -> records`: deliberately
  narrow UTF8 data-only subset, ID;P header, exact C;Xcol;Yrow;Kvalue rows,
  E end, LF or CRLF, coordinates 1-based within 16,384×1,048,576, at most
  1,024 unique cells. Values exact canonical int64, uppercase TRUE/FALSE,
  or double-quoted literal text (doubled quotes unescaped, semicolons inside
  quotes allowed). Reject every other record, format, implicit coordinate,
  formula, extra token, control or duplicate. Input text ≤256 KiB.
  Returns original-order row,column,value records. Does not support entire
  SYLK grammar or spreadsheet evaluation.

Example: parse a supplied simple ar archive, then report repeated content
claims from its computed manifest:

```loom
loom 1;
formula review_saved_archive;
input data: string;
let manifest = archive.ar_member_manifest@1.0.0(data=$inputs.data);
let duplicates = archive.group_identical_content@1.0.0(manifest=$steps.manifest);
output manifest=$steps.manifest;
output duplicates=$steps.duplicates;
```

Example: prepare typed sheet records from a saved data-only SYLK export;
a later formula can project cells or group them without invoking a spreadsheet.

```loom
loom 1;
formula review_saved_sylk;
input text: string;
let cells = worksheet.decode_sylk_cells@1.0.0(text=$inputs.text);
let count = records.count@1.0.0(rows=$steps.cells);
output cells=$steps.cells;
output count=$steps.count;
```
