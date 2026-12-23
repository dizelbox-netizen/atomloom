# Saved PCX, TIFF and CAF byte interchange

Pure supplied bytes/typed data only. No file access, device access, rendering,
playback, resampling or external actions. Canonical padded Base64, raw output
and input ≤256 KiB, JSON output ≤1 MiB, whole refusal/cancellation.

* `image.decode_pcx_rgb24(bytes_base64)` /
  `image.encode_pcx_rgb24(image)`: restricted PCX v5, RLE encoding, 8-bit
  three color planes, inclusive header bounds, even bytes-per-line,
  no trailing palette. Run lengths 1..63 and no cross-plane runs in this
  profile; row padding ignored on read, zeroed on write. Object
  `{width,height,rgb_base64}` (interleaved RGB row-major), ≤65536 samples,
  bounded padded expansion; canonical origin zero header and RLE. No
  palette, color management or rendering.
* `image.decode_tiff_uncompressed_samples(bytes_base64)` /
  `image.encode_tiff_uncompressed_samples(image)`: restricted classic TIFF,
  little/big endian, single first IFD, uncompressed 8-bit BlackIsZero grayscale
  or RGB chunky samples, one strip, 9 required baseline tags (optional planar
  tag must equal1), SHORT/LONG scalar and SHORT bits array, disjoint header/
  directory/strip/out-of-line bits extents with only zero padding/gaps.
  No additional metadata/tags, orientations, multiple strips or compression.
  `{width,height,channels,endian,samples_base64}`, ≤65536 interleaved samples.
  Writer emits canonical 10-tag one-strip directory in selected endian.
* `file.decode_caf_pcm16_samples(bytes_base64)` /
  `file.encode_caf_pcm16_samples(audio)`: restricted Core Audio Format v1,
  desc chunk exactly 32 bytes immediately followed by data, flags 0/2 for
  big/little-endian signed PCM16 (no float), exact integral sample rate
  1..384000, 1..8 channels, 1 frame per packet, edit count zero, no other
  chunks, ≤16384 signed interleaved samples. Object
  `{endian,channels,frames,sample_rate,samples}`, exact count, no compressed
  data or interpretation.

Editable TIFF and CAF formulas and independent struct byte-oracle checker
under `examples/saved-raster-audio`.
