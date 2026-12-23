# Bounded portable binary codecs

Pure supplied values only. No file opens, writes, object execution,
model loading, rendering, external reads or data sharing.
Canonical standard Base64 for binary values, input/output binary profile
≤256 KiB except encoded QOI can exceed input size (compact JSON output
≤1 MiB for every operation). Malformed/oversized/canceled input refuses
wholly.

* `image.encode_qoi_rgba@1.0.0(rgba_base64:string,width:int64,height:int64) -> string`:
  positive dimensions, ≤65,536 pixels, exactly width×height×4 supplied
  top-down RGBA bytes. Emit valid QOI with RGBA channels, colorspace
  field 0, run/index/diff/luma/RGB/RGBA coding and final marker.
  Returns canonical Base64; no color conversion or image display.
* `file.encode_npy_integer_tensor@1.0.0(descr:string,shape:array,values:array) -> string`:
  NumPy NPY v1 little/big endian fixed integer |i1/|u1, i/u2/4/8;
  rank1–4, positive dims, product≤65,536, exact signed int64 values
  representable in chosen dtype; unsigned limited to nonnegative
  int64. Deterministic ASCII header, row-major payload, no Python eval,
  object dtype or executable payload. Base64 result ≤256 KiB decoded.
* `file.encode_cbor_value@1.0.0(document:object) -> string`: closed
  {value} wrapper with signed int64, bool/null, UTF8 string, arrays,
  binary tagged object {bytes_base64}, or explicit ordered
  {map:[{key:string,value}...]} (unique literal string keys).
  Emit shortest definite-length CBOR integer/length arguments,
  map order as supplied (not sorted canonical maps), no tag/float/
  indefinite or executable type. ≤32 depth, ≤4,096 source value nodes
  incl map keys, ≤256 KiB output binary. No automatic conversion of
  untagged arbitrary object to map.
* `image.decode_tga_rgba@1.0.0(data:string) -> object`: true-color
  TGA type2 raw or type10 RLE, no color map, 24-bit BGR (opaque) or
  32-bit BGRA, exact image-ID skip and packet framing, orientation
  bits normalized to top-down/left-right, ≤65,536 pixels, exact end
  (no footer/extensions), no interleaving. Return width,height,
  rgba_base64; no color profile, image display or other TGA types.
* `file.inspect_safetensors_manifest@1.0.0(data:string) -> object`:
  little-endian 8-byte bounded JSON header length ≤64 KiB, duplicate
  names refused, exact closed tensor descriptors dtype,shape,data_offsets,
  known fixed-width BOOL/U8/I8/U16/I16/F16/BF16/U32/I32/F32/U64/I64/F64,
  rank≤8, nonnegative dimensions, exact byte product/offsets, no
  overlapping data or holes and entire payload covered (empty tensors
  permitted on span boundaries). ≤128 tensor entries, optional ≤128
  string-only metadata entries validated but not returned. Literal name
  order, no U+FFFD in names/metadata, return header_bytes,payload_bytes
  and tensors {name,dtype,shape,offset,bytes}. No tensor values or model
  loading, no weight provenance or numerical validity claims.
* `file.decode_stl_binary_triangles@1.0.0(data:string) -> object`:
  binary STL with 80 opaque header bytes, uint32 triangle count≤512,
  exact 50-byte triangle records. Return triangles in source order,
  ordinal, normal and three vertices (three exact coordinates each),
  attribute word. Every finite IEEE754 binary32 coordinate returns
  bits_hex (big-endian 8 hex digits) and exact reduced rational
  numerator/denominator strings, preserving signed-zero bit pattern;
  refuse NaN/infinity. No interpretation of attribute as color,
  no normal/topology/manifold/solid validity inference or rendering.

An editable composition can hand the exact generated QOI bytes to a
later decoder; no external image tool is needed.

```loom
loom 1;
formula encode_saved_pixels;
input rgba_base64: string;
input width: int64;
input height: int64;
let data = image.encode_qoi_rgba@1.0.0(rgba_base64=$inputs.rgba_base64,width=$inputs.width,height=$inputs.height);
output data=$steps.data;
```
