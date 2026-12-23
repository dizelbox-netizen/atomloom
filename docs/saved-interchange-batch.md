# Bounded saved data interchange

All six pure operations work on supplied values only, not paths, files,
networks, rendering or execution. Canonical standard Base64 on binary
ports; input text or decoded bytes ≤256 KiB; compact output JSON ≤1 MiB.
Malformed, oversized or canceled operations refuse wholly.

* `file.decode_protobuf_wire@1.0.0(data:string) -> records`: schema-free
  protobuf wire profile; canonical minimal uint64 varints, legal nonzero
  field number ≤536,870,911, types 0,1,2,5 only, exact bounded values
  (groups refused), ≤4,096 fields. Each ordered record ordinal, offset,
  field, kind (varint/fixed64/bytes/fixed32), value (unsigned decimal
  string for numbers or canonical Base64 for length-delimited bytes).
  No ZigZag/signed/schema interpretation, recursive message decode,
  generated objects, payload execution or type inference.
* `file.decode_wkb_geometry@1.0.0(data:string) -> object`: narrow OGC
  standard 2D WKB Point, nonempty LineString (≥2 points), Polygon
  (1–256 rings, each ≥4 points with numerical first/last coordinate
  equality). Both endian, no EWKB/SRID/Z/M or multipart. ≤4,096 points,
  complete exact payload, finite binary64 only. Return type and
  coordinates, each axis exact bits_hex and reduced rational
  numerator/denominator strings preserving signed-zero pattern.
  No projections, topology, geodetic inference, rendering, or validity
  beyond stated framing/ring closure.
* `file.decode_rtf_plain@1.0.0(text:string) -> string`: deliberately
  narrow literal {\rtf1\ansi ...} header and balanced groups ≤32;
  printable ASCII, raw CR/LF ignored, escaped braces/backslash and
  printable ASCII hex escapes; par/line/tab, plain/ulnone and simple
  b/i/ul/strike toggles, uc1, signed UTF16 u control with exact '?'
  fallback and adjacent surrogate pair. Unknown controls, destinations,
  object/field/link/macro data, unbalanced or malformed groups refuse.
  Returns text only, formatting discarded; not a general RTF decoder.
* `file.decode_nrrd_integer_tensor@1.0.0(data:string) -> object`:
  NRRD0005 raw inline profile only, LF/CRLF blank separator, printable
  ASCII header ≤4KiB, optional comment lines, exactly type,dimension,
  sizes,encoding and endian for multibyte types. uint8/int8,
  uint16/int16,uint32/int32,int64; rank1–4, positive dimensions,
  product≤65,536, exact payload size. Return kind,shape,flat values
  in stored NRRD order (first axis fastest); no external data file,
  compression, metadata, floating values or scientific execution.
* `encoding.quoted_printable_encode_bytes@1.0.0(data:string) -> string`:
  binary-preserving deterministic quoted-printable body, printable
  33–126 except '=' literal, all other bytes uppercase =HH including
  spaces, tabs and CR/LF. Soft =CRLF wrapping at ≤76 physical bytes,
  no inserted hard line breaks, returns ASCII text only.
* `encoding.uu_encode_bytes@1.0.0(data:string) -> string`: traditional
  complete uuencode block with fixed inert begin 600 data header,
  chunks of ≤45 bytes, 6-bit groups and canonical backtick zero
  shorthand/zero line, LF and end. No filename or mode input,
  no path interpretation or writing.

Editable example:
```loom
loom 1;
formula review_saved_wire;
input data: string;
let fields = file.decode_protobuf_wire@1.0.0(data=$inputs.data);
output fields=$steps.fields;
```
