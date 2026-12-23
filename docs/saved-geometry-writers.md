# Saved generic geometry and artifact serializers

Pure caller-provided data only, no device programming, navigation, execution,
fabrication or file writes. Text and raw binary ≤256 KiB, JSON output ≤1 MiB,
whole rejection/cancellation.

* `file.encode_obj_mesh(mesh)`, `file.encode_ply_ascii_mesh(mesh)`,
  `file.encode_vtk_legacy_mesh(mesh)`: existing decoder shape
  `{vertices,faces}`; vertices are exact triples of reduced canonical
  `{numerator,denominator}` strings, faces zero-based in-bounds integer
  indexes. Coordinates require terminating exact plain decimals ≤128
  characters; ≤4096 vertices/1024 faces/64 indexes per face/16384 total.
  Writers respectively emit OBJ v/f (one-based output indexes), PLY ASCII1.0
  double properties and polygon lists, VTK legacy 3.0 ASCII POLYDATA with
  correct POINTS/POLYGONS counts. No tessellation, conversion, floating
  arithmetic or geometry validation.
* `image.encode_pfm_samples(image)`: decoder shape
  `{width,height,channels,endian,scale,samples}`; channels 1/3, ≤4096 samples,
  positive finite decimal scale reduced rational, explicit big/little endian,
  per sample lower-case bits_hex and exact canonical scaled rational checked
  against finite IEEE binary32. Writes raw Pf/PF, signed scale endian marker,
  bottom-to-top rows as PFM specifies, no normalization or pixel conversion.
* `file.encode_nmea_sentences(records)`: existing literal decoder rows
  `{ordinal,talker,sentence,fields}`, sequential ordinals, 2/3 uppercase
  alphanumeric IDs, printable ASCII fields excluding commas and protocol
  delimiters, preserves empty fields, computes XOR checksum, ≤80-char lines/
  4096 rows. No coordinate/time interpretation or navigation.
* `file.encode_intel_hex_segments(document)`: exact saved decoder object
  `{segments:[{address,bytes,data_base64}],entry}`, ascending nonoverlapping
  nonadjacent maximal segments, 32-bit address range, exact byte count and
  canonical Base64, ≤65536 bytes/4096 segments/8192 output lines. Emits type04
  base records as necessary, type00 data records (≤64 bytes, no crossing
  64-KiB boundary), optional literal segment/linear entry metadata type03/05,
  EOF and two's-complement byte checksums. No device access, programming or
  interpretation/execution of bytes.

Editable generic rational mesh and PFM formulas plus independent both-DSL
oracle under `examples/saved-geometry-write`.
