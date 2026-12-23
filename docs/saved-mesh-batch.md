# Portable image encoders, binary values and mesh input

All six operations are pure; data is supplied directly, never acquired
from a path, external service, application, executable, or rendering
engine. Input text/binary ≤256 KiB, compact JSON output ≤1 MiB.
Malformed, oversized or canceled inputs refuse with no partial data.

* `image.encode_bmp_rgb24@1.0.0(rgb_base64:string,width:int64,height:int64) -> string`:
  exact canonical Base64 top-down RGB bytes, positive dimensions and
  ≤65,536 pixels, deterministic 24-bit BI_RGB BITMAPINFOHEADER,
  positive height (bottom-up storage), BGR order, 4-byte alignment
  with zero padding. Output Base64 ≤256 KiB decoded; no color conversion.
* `image.encode_tga_rgba@1.0.0(rgba_base64:string,width:int64,height:int64) -> string`:
  exact top-down RGBA bytes and ≤65,536 pixels, dimensions fit uint16,
  deterministic type10 RLE true-color packets (run ≥2, raw otherwise),
  ≤128 pixels/packet, no row crossing, 32-bit BGRA and top-left origin,
  no palette, image ID, footer or extensions. Output Base64 ≤256 KiB;
  no rendering or color conversion.
* `file.encode_bencode_value@1.0.0(document:object) -> string`:
  closed {value} wrapper, exact int64, arrays, bytes tagged
  {bytes_base64} and dictionaries tagged {dictionary:[{key_base64,value}...]}.
  Canonical integer and decimal byte lengths, sort literal raw dictionary
  keys, reject duplicate keys; no null/bool/text coercion. Output Base64;
  ≤4,096 nodes incl keys, depth≤32, decoded output ≤256 KiB.
* `file.encode_messagepack_value@1.0.0(document:object) -> string`:
  closed {value} wrapper with signed int64, bool/null, strict UTF8
  string, arrays, bytes tagged {bytes_base64}, or explicit ordered
  {map:[{key:string,value}...]}; unique literal keys. Deterministic
  smallest integer and definite length prefix for admitted values,
  map order preserved; no floating/extension/timestamp or arbitrary
  object coercion. ≤4,096 nodes incl keys, depth≤32, output Base64
  decoded ≤256 KiB.
* `file.decode_obj_mesh@1.0.0(text:string) -> object`: strict ASCII
  subset, blank lines and # comments, only v x y z and f index...
  directives (no normals, texture coords, slashes, materials, external
  refs, forward vertex refs or executable directives). Face indices
  plain signed canonical integers; positive 1-based and negative
  relative-to-current-vertex-count converted to zero-based. Return
  vertices as exact decimal rational numerator/denominator strings and
  faces as arrays of indices. Coordinates accept signed decimal/scientific
  lexical values with bounded length128/exponent ±64; no float rounding.
  ≤4,096 vertices, ≤1,024 faces, 3–64 indices/face, ≤16,384 total indices.
  No triangulation, topology, manifold or printability claims.
* `file.decode_ply_ascii_mesh@1.0.0(text:string) -> object`: closed
  ASCII PLY 1.0 header, ordered vertex element with exactly float or
  double x/y/z, face element with property list uchar int vertex_indices,
  comment lines allowed in header, no other elements/properties or
  binary modes. Exact number of vertex/face rows, same bounded decimal
  rational coordinates (lexical exact, not IEEE-rounded), 0-based valid
  face indices; same vertex/face/index limits as OBJ. Same typed output,
  no topology or render.

An example of comparing supplied geometry after independent import:

```loom
loom 1;
formula review_saved_mesh;
input text: string;
let mesh = file.decode_obj_mesh@1.0.0(text=$inputs.text);
output mesh=$steps.mesh;
```
