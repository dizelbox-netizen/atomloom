# Saved science interchange and image data

Six pure transforms accept explicit values from the caller. Canonical
standard Base64 for binary, input text/decoded binary ≤256 KiB,
compact JSON output ≤1 MiB; malformed, oversized or canceled inputs
refuse wholly. No external data/file access, model or document execution,
rendering, media playback or inferred truth.

* `file.encode_protobuf_wire@1.0.0(fields:records) -> string`:
  schema-free closed rows {field,kind,value}, field 1–536870911,
  kind varint/fixed32/fixed64 with canonical unsigned decimal string
  (fixed32 bounded uint32; other uint64) or bytes with canonical Base64.
  Original row order, canonical minimal varints and little-endian fixed
  values, ≤4,096 fields, decoded output ≤256 KiB. No schema, sign/ZigZag
  inference or generated messages. To re-encode an inspected wire
  inventory, explicitly project these three fields.
* `file.encode_wkb_geometry@1.0.0(geometry:object) -> string`:
  closed {type,coordinates}, narrow 2D Point/LineString/Polygon; axes
  are closed {bits_hex,numerator,denominator} objects matching the
  exact finite IEEE754 binary64 value (16 lowercase hex digits,
  reduced rational string identity, including signed-zero bits).
  ≤4,096 points, nonempty line ≥2, polygon 1–256 rings ≥4 points each
  with numeric closure. Emit canonical little-endian WKB, no EWKB,
  multipart, SRID, topology repair, geodetic inference or reprojection.
* `file.encode_nrrd_integer_tensor@1.0.0(kind:string,shape:array,values:array,endian:string) -> string`:
  deterministic NRRD0005 inline raw header and payload, uint8/int8,
  uint16/int16,uint32/int32,int64; endian none for bytes or little/big
  for multibyte, rank1–4, positive dims, ≤65,536 product and exact
  representable signed int64 inputs, stored first axis fastest.
  Output ≤256 KiB decoded. No floats, external data, compression.
* `image.decode_xpm2_rgba@1.0.0(text:string) -> object`: plain ! XPM2
  ASCII, exact width/height/color-count/chars-per-pixel header,
  ≤65,536 pixels, ≤256 palette entries, 1–4 chars/symbol, literal
  unique symbols (including spaces), exact c #RRGGBB or c None
  palette syntax, exact row lengths and known symbols, LF or CRLF.
  Return width,height,canonical rgba_base64 top-down pixels, transparent
  None becomes zero RGBA. No C code, named colors, extensions or display.
* `image.decode_farbfeld_rgba16@1.0.0(data:string) -> object`: exact
  farbfeld eight-byte signature and big-endian uint32 dimensions,
  positive width/height, ≤16,384 pixels, exactly 4×uint16 channels
  per pixel. Return width,height,flat rgba16 array of exact int64 values
  in wire order, no quantization, gamma conversion or rendering.
* `file.decode_vtk_legacy_mesh@1.0.0(text:string) -> object`: narrow
  ASCII legacy VTK Version 3.0 POLYDATA, opaque ignored title,
  POINTS float/double, POLYGONS only, exact declared point and polygon
  token totals; same bounded signed-decimal rational coordinates and
  zero-based index contract as OBJ/PLY. ≤4,096 vertices, ≤1,024 faces,
  3–64 indices each and ≤16,384 total. Return vertices and faces;
  no attributes, other datasets, binary, topology/quality inference.

Editable example:
```loom
loom 1;
formula encode_saved_wire;
input fields: records;
let data = file.encode_protobuf_wire@1.0.0(fields=$inputs.fields);
output data=$steps.data;
```
