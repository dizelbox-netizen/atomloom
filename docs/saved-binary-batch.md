# Bounded binary data transforms

All six pure atoms accept canonical standard Base64 `data:string`,
decoded ≤256 KiB, return a typed object with compact JSON ≤1 MiB.
No files, network, evaluation, object construction hooks, executable
data, writes or rendering. Malformed/oversized/canceled input refuses
wholly.

* `file.decode_npy_integer_tensor@1.0.0`: narrow NumPy NPY v1.0 header
  with exact ordered descr, fortran_order=False, shape fields and ASCII
  string/tuple syntax (no Python parser/eval), valid 16-byte alignment,
  newline, bounded header ≤4KiB. Integer dtypes |i1/|u1,
  little/big endian i/u2/4/8; unsigned values must fit int64.
  Rank 1–4, positive dimensions, product ≤65,536, exact payload.
  Return descr, shape and flattened row-major values; no object,
  float, structured, scalar, zero-size or Fortran arrays.
* `image.decode_qoi_rgba@1.0.0`: QOI header (channels 3/4, colorspace
  0/1), ≤65,536 pixels, exact index/diff/luma/run/RGB/RGBA byte
  stream and exact eight-byte trailer. Return width,height, declared
  channels/colorspace and canonical rgba_base64 (top-down RGBA bytes);
  no display/color conversion, reject run overrun and extra bytes.
* `image.decode_bmp_rgb24@1.0.0`: strict BMP BITMAPINFOHEADER 40-byte,
  offset 54, one plane, 24-bit uncompressed BI_RGB, no palette,
  exact file and optional image declared size, positive width/signed
  nonzero height, ≤65,536 pixels. Stride rounded to four bytes,
  padding ignored, negative height top-down and positive bottom-up
  normalized to top-down RGB bytes. Return width,height,rgb_base64.
  No color profile, compression or other headers.
* `file.decode_bencode_value@1.0.0`: exact signed int64 canonical
  integer syntax, byte strings with canonical decimal lengths, lists,
  strictly increasing literal byte dictionary keys (no duplicates).
  Return {value}; represent bytes as {bytes_base64},
  dictionaries as {dictionary:[{key_base64,value}...]}; lists remain
  arrays. No torrent-specific interpretation, URL access, or UTF8
  guessing.
* `file.decode_messagepack_value@1.0.0`: bounded MessagePack scalar
  signed/unsigned int64 (unsigned must fit), bool/null, strict UTF8
  text, binary, definite arrays, string-key maps (unique literal keys).
  Return {value}; binary represented as {bytes_base64}, maps as
  {map:[{key,value}...]} preserving wire order, no collisions with
  reserved tagged objects because source maps use this explicit form.
  No float, extension, timestamp or decoder hooks.
* `file.decode_cbor_value@1.0.0`: CBOR definite-length subset,
  shortest integer/length argument encodings, signed int64,
  bool/null, strict UTF8 text, arbitrary byte strings, arrays,
  string-key unique maps; same tagged result as MessagePack.
  Map order preserved (not canonical-order requirement); no tags,
  floats, indefinite lengths or simple values outside bool/null.

All three structured parsers require a single value consuming all bytes,
depth ≤32 and total source nodes ≤4,096, counting dictionary/map keys.
No coercion of binary to text or numbers to float.

Editable example:
```loom
loom 1;
formula review_saved_cbor;
input data: string;
let decoded = file.decode_cbor_value@1.0.0(data=$inputs.data);
output decoded=$steps.decoded;
```
