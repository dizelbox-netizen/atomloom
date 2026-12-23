# Saved developer format transforms

These v1.0.0 operations only transform the exact supplied bytes or values.
No source lookup, file access, device access, package install, network or
command interpretation. All positional fields are zero-based.

- **version.order_saved_semver(versions:array) → records**: strict SemVer
  syntax, ascending precedence, stable input order on equal precedence.
  Each result contains ordinal and precedence_group; group numbers start at
  zero, equal precedence shares the group. Build metadata does not affect
  precedence. Compares arbitrarily wide bounded numeric labels as digits,
  not machine integers. Up to 512 strings, max 256 bytes each. No v-prefix,
  range evaluation, registry lookup, or input version echo.
- **units.parse_byte_quantity(text:string) → int64**: exact nonnegative
  byte counts from canonical ASCII decimal (up to nine fractional digits)
  then one space and B/kB/MB/GB/TB/PB/EB or KiB/MiB/GiB/TiB/PiB/EiB.
  Fractional bytes, ambiguous KB, signed/implicit units and overflow refuse.
- **text.utf16_offsets_to_utf8(text:string, offsets:array) → records**:
  converts explicit UTF-16 code-unit boundaries to UTF-8 byte boundaries,
  preserves caller order and repetitions, accepts final boundary, rejects
  a position inside a surrogate pair instead of rounding. No content echo.
- **text.line_byte_spans(text:string) → records**: start inclusive/end
  exclusive byte offsets of each logical line without terminator; records
  LF, lone CR or CRLF width as terminator_bytes. Terminated input has a
  final empty line; empty input is one empty line. No source text echoed.
- **binary.decode_uvarint_stream(data:string) → records**: concatenated
  canonical unsigned base-128 integers in strict standard padded Base64.
  Returns start/encoded byte width/value_decimal, including exact uint64 max.
  Empty wire gives zero records. Rejects overlong, overflow or unfinished
  values. No protobuf field/schema assumptions and no packet actions.
- **binary.extract_bit_fields_u64(value:string, fields:records) → records**:
  canonical unsigned decimal uint64 and up to 64 explicit offset/width/
  signed rows. Bit 0 is least significant; signed fields use two's
  complement. Overlapping views are intentional, field order preserved.
  Returns only ordinal and exact decimal string (including full uint64).
  No device/register schema, unit inference or interpretation.

Text offsets/spans accept up to 128 KiB valid UTF-8 and 512 requested
boundaries/returned lines respectively. Varints are capped at 512 values
and each value is at most ten bytes. Invalid, out-of-range or canceled
operations return no partial result.
