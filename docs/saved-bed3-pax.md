# Saved BED3 and POSIX pax extended-record codecs

Four pure version 1.0.0 atoms for canonical saved text. No filesystem access, extraction, modification, biological interpretation, path application or network operations. Format text ≤262,144 bytes, ≤4096 rows, JSON result ≤1 MiB, errors/cancellation refuse the whole input. Duplicate rows and order are preserved.

* `file.decode_bed3_intervals_int(text:string):records` and `file.encode_bed3_intervals_int(rows:records):string` support a restricted BED3 file: closed records `{chrom:string,start:int64,end:int64}`, ASCII chromosome label (1–256 bytes, letters, digits, dot, hyphen, underscore, colon), exactly three tab-separated fields, canonical unsigned decimal coordinates within signed int64 range, `0 <= start < end`, and LF ending for every line. Empty stream is accepted; no leading zero except zero, BOM, comments, headers, track/browser directives, optional columns, whitespace normalization, CRLF or zero-width intervals. Coordinates are zero-based half-open; no reference assembly/contig existence or biological validity assertion. Compose contig filtering and existing interval overlap/audit atoms on saved data.
* `file.decode_posix_pax_extended_records(text:string):records` and `file.encode_posix_pax_extended_records(records:records):string` support a canonical POSIX PAX extended-header **body** only (the contents of tar x or g extension records, not a complete tar archive). Closed records `{key:string,value:string}`. Each record is decimal byte length, space, key, equals, value, LF; decimal length includes every byte including its own digits. Key is 1–256 ASCII bytes, letters/digits/dot/underscore/hyphen. Value is UTF-8 without C0, DEL or U+FFFD; empty value and equals inside values are allowed, but no embedded newline. Choose the least self-inclusive length at decimal digit boundaries; e.g. `9 path=a\n` is canonical, and `10 path=a\n` (also self-inclusive) is refused by this profile. The codec preserves duplicate metadata keys and empty values as inert records, does not apply last-wins/deletion semantics, and treats slash/dot sequences in values as text, not paths.

Check the editable formulas under `examples/saved-bed3-pax`. The independent Python oracle uses formatting and independent byte length search, plus a real in-memory Python `tarfile.PAX_FORMAT` extension-body fixture (synthetic values only). At the native gate:

```sh
python3 -B examples/saved-bed3-pax/check.py /absolute/path/to/atomloom EXPECTED_CLI_SHA256
```

The checker compares the exact portable and text DSL results, canonical boundary cases, malformed cases, and cap refusals. The native Go unit test covers pre-cancellation, malformed inputs and literal fixture bytes.
