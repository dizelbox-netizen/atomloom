# Exact saved sample and tensor serializers

Pure supplied typed values only, no model execution, file writes, rendering,
physical fabrication, playback, device access or network. Canonical padded
Base64 output, raw ≤256 KiB, JSON output ≤1 MiB; whole rejection/cancellation.
These operations complement existing saved-data decoders.

* `file.encode_safetensors_integer_tensor(tensor)`: single named tensor,
  `{name,dtype,shape,values}`, exact int64 values restricted to target signed/
  unsigned 8/16/32/64-bit dtype (U64 limited to signed-int64 positive range),
  rank≤8, nonnegative shape and exact product including scalar/zero dims,
  ≤65536 elements and byte cap. Canonical padded JSON header and little-endian
  payload; no weights/model execution or metadata.
* `file.encode_mat_v4_integer_matrix(matrix)`: `{name,kind,endian,rows,
  columns,values}`; one full real MAT v4 matrix, strict ASCII identifier,
  positive dimensions, exact column-major input order, little/big endian,
  int32/int16/uint16/uint8, ≤65536 elements; no transpose or computation.
* `image.encode_netpbm_raw_samples(image)`: `{width,height,channels,max_sample,
  samples}`; channels 1/3, max 1..65535, exact row-major interleaved values
  0..max, ≤65536 samples. P5/P6 with single LF header separator, byte or
  big-endian 16-bit samples.
* `image.encode_pbm_bitmap(image)`: `{width,height,bits}`, positive
  dimensions and exact ≤65536 row-major integer 0/1, raw P4, MSB-first row
  packing and zeroed row padding. No inversion or resampling.
* `file.encode_au_pcm16_samples(audio)`: `{rate_hz,channels,frames}`, exact
  integral 1..384000 Hz, 1..8 channels, ≤4096 sample frames of exact signed
  int16 channel values, .snd encoding 3, fixed 24-byte header and big-endian
  PCM. No audio synthesis or processing.
* `file.encode_stl_binary_triangles(mesh)`: `{triangles:[{ordinal,normal,
  vertices,attribute}]}` ≤512 triangles; ordinal matches input position,
  3-component normal and exactly 3 vertices, each component
  `{bits_hex,numerator,denominator}` as decoder output. Valid finite binary32
  bits including signed zero, exact reduced rational agreement checked, no
  floating-point rounding or geometry adjustment. Attribute uint16, zeroed
  80-byte header, little-endian record framing; no semantic geometry validation.

Editable P4 and MAT formulas and independent struct/byte roundtrip checker
under `examples/saved-sample-write`.
