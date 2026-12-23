# Bounded saved format inventories

All six atoms consume strict canonical standard Base64 in `data:string`.
They are pure; no filesystem, external reads, extraction, execution, SQL,
image/media/font decode, or user profile. Inputs in the narrow profiles
are capped at 256 KiB decoded, except TAR (existing 1 MiB USTAR admission).
Compact output ≤1 MiB; cancel or malformed framing refuses wholly.

* `archive.tar_content_manifest@1.0.0 -> records`: existing strict USTAR
  admission (bounded archive, unique safe names, regular files/directories,
  two zero end blocks, no links/extension members); stream actual regular
  member bytes through SHA-256, verify member length. Return path, kind,
  bytes, sha256 (null for directories) in literal path order, maximum 1,024
  entries. Not a signature, provenance, or extraction-safety certificate.
* `archive.zlib_decode_bytes@1.0.0 -> string`: one RFC1950 zlib stream,
  standard zlib checksum verified on complete EOF, no preset dictionary,
  concatenated streams, or trailing bytes. Output canonical Base64;
  decompressed data ≤256 KiB. Not a raw DEFLATE or gzip decoder.
* `image.inspect_png_chunks@1.0.0 -> records`: validate signature, bounded
  exact length framing, ASCII chunk types/reserved bit, CRC32 for every
  chunk, first 13-byte IHDR (unique), at least one contiguous IDAT run,
  final empty IEND and no trailing bytes. Return type, original byte offset
  of length field, data bytes, unsigned crc32 as int64. Max 1,024 chunks.
  Does not validate all PNG semantic rules, IHDR values, LZ stream,
  ancillary data, palette, or pixel validity; CRC is not authenticity.
* `file.inspect_sqlite_header@1.0.0 -> object`: SQLite3 header signature,
  power-of-two page size 512–65,536 (16-bit field 1 maps to 65,536),
  complete whole pages, read/write version 1 or 2, payload fractions,
  usable-page minimum, known schema-format/encoding enums. Returns
  page_size, actual_pages, declared_pages, declared_size_current (nonzero
  declared page count and file-change counter equals version-valid-for;
  if asserted current, must match actual pages), write_version,
  read_version, reserved_bytes, schema_format, text_encoding, user_version,
  application_id. Does not open database, parse records, inspect WAL,
  enforce page-level validity, verify freshness, or imply recoverability.
* `file.inspect_riff_chunks@1.0.0 -> object`: classic little-endian RIFF
  only (not RF64/RIFX), exact declared file size, printable four-byte
  form/chunk IDs, bounded top-level framing and zero odd-length padding.
  Returns form, total bytes, original-order chunks (id, byte offset of
  chunk header, payload bytes, padding bytes); repeated IDs allowed;
  ≤1,024 chunks. Does not descend LIST or validate codec/media contents.
* `file.inspect_sfnt_tables@1.0.0 -> object`: single TrueType 0x00010000
  or OpenType OTTO sfnt only; 1–128 unique printable four-byte tags,
  exact offset-directory search fields, nonempty aligned bounded ranges,
  no overlapping padded ranges, zero pad bytes. Report per-table
  declared/computed unsigned checksums as exact int64 and boolean matches;
  sum big-endian 32-bit words modulo 2^32 with zero pad, treating the
  head checkSumAdjustment word as zero. Mismatch is an observation,
  malformed ranges refuse. Report format and tables in directory order.
  No TTC/WOFF, font parsing or rendering, whole-font checksum,
  font semantic validation, or authenticity claims.

Example: produce a content manifest from a saved TAR byte value and count
regular/directory entries in an editable formula:

```loom
loom 1;
formula review_saved_tar;
input data: string;
let manifest = archive.tar_content_manifest@1.0.0(data=$inputs.data);
let count = records.count@1.0.0(rows=$steps.manifest);
output manifest=$steps.manifest;
output count=$steps.count;
```
