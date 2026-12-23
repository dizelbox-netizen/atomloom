# Exact saved numeric/sample transforms

Pure caller-supplied values only, canonical standard Base64 for byte
ports, decoded binary ≤256 KiB, compact JSON output ≤1 MiB. No live
file access, model loading, rendering, rescaling, external service or
execution. Malformed/oversized/canceled inputs refuse wholly.

* `file.decode_safetensors_integer_tensor@1.0.0(data:string,name:string) -> object`:
  reuse the existing strict SafeTensors manifest admission (closed JSON
  descriptors, exact offsets and coverage, supported widths) before
  selecting the exact named integer tensor I/U8,16,32,64. Little-endian
  values in stored order, unsigned must fit int64; ≤65,536 elements.
  Return name,dtype,shape,values; unknown name refuses. No floats, model
  execution or weight provenance; other supplied tensor contents not
  returned.
* `file.decode_mat_v4_integer_matrix@1.0.0(data:string) -> object`:
  narrow single MATLAB Level 4 full real integer matrix, MOPT machine
  IEEE little 0 or big 1, order digit zero, precision 2=int32,
  3=int16,4=uint16,5=uint8, matrix type 0. Positive dimensions,
  imag flag zero, bounded printable ASCII identifier with NUL,
  exact file length, ≤65,536 integer entries. Return name,kind,endian,
  rows,columns and flat values in stored column-major order.
  No sparse/text/complex/multiple matrices, MAT v5 or scripts.
* `file.encode_idx_integer_tensor@1.0.0(kind:string,shape:array,values:array) -> string`:
  exact IDX rank1–4 positive dimensions, uint8/int8/int16/int32,
  big-endian dimension words and signed values range-checked,
  ≤65,536 elements and ≤256 KiB decoded output; return Base64.
  No floating or tensor execution.
* `image.encode_farbfeld_rgba16@1.0.0(width:int64,height:int64,rgba16:array) -> string`:
  exact positive dimensions and width×height×4 unsigned 16-bit channels,
  ≤16,384 pixels, big-endian farbfeld signature/dimensions/channels,
  flat wire order preserved. Base64 result; no gamma or quantization.
* `image.encode_xpm2_rgba@1.0.0(width:int64,height:int64,rgba_base64:string) -> string`:
  ≤65,536 pixels, exact top-down RGBA bytes, ≤256 distinct colors,
  opaque RGB or transparent black only (refuse partial transparency
  and nonblack alpha-zero to avoid information loss). Deterministic
  first-seen palette with two-character printable symbols, lowercase
  #rrggbb/None, plain executable-free XPM2 LF text.
* `image.decode_netpbm_raw_samples@1.0.0(data:string) -> object`:
  raw binary P5/P6 only, comments/ASCII whitespace before max value,
  positive dimensions/max 1–65535, one final whitespace separator
  (CRLF treated as one), remaining payload exact one-byte or
  big-endian two-byte samples, each ≤declared max, ≤65,536 total
  channel samples. Return width,height,channels,max_sample,samples
  in stored order. No normalization, gamma, PNG conversion or P1–P4.

Example exact IDX encoding, with editable structured inputs:

```loom
loom 1;
formula encode_saved_idx;
input kind: string;
input shape: array;
input values: array;
let data = file.encode_idx_integer_tensor@1.0.0(kind=$inputs.kind,shape=$inputs.shape,values=$inputs.values);
output data=$steps.data;
```
