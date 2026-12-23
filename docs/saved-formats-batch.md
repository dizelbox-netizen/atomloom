# Saved data container transforms

These six pure profiles receive explicit text/bytes only. Canonical
standard Base64 binary input, source ≤256 KiB, compact JSON output
≤1 MiB. No actual files, electronics, network, device flashing,
rendering, playback, or location services. Invalid, oversized or
canceled inputs refuse wholly.

* `file.decode_intel_hex_segments@1.0.0(text:string) -> object`:
  LF/CRLF Intel HEX lines, exact byte counts/checksums, type 00 data,
  01 final EOF, 02 segment / 04 linear base, optional single 03/05
  start address, strict record geometry and 32-bit address bounds.
  Reject overlapping input bytes, including identical repeats.
  ≤8,192 lines, ≤65,536 supplied bytes, ≤4,096 disjoint output segments.
  Return sorted contiguous segments {address,bytes,data_base64}
  and entry (null or {kind,address}); never fill holes or target a device.
* `file.decode_motorola_srec_segments@1.0.0(text:string) -> object`:
  strict count and ones-complement checksum, optional S0 first header
  (ignored), one consistent data-address width S1/S2/S3, optional
  S5/S6 record count verified, exactly final matching S9/S8/S7 entry.
  Reject overlaps, missing termination, out-of-width addresses.
  Same bounded lines/data/segments. Return segments and entry_address,
  not executable actions.
* `file.decode_nmea_sentences@1.0.0(text:string) -> records`: narrow
  $-prefixed standard five-character alphanumeric ID (two talker,
  three sentence), printable ASCII comma fields, uppercase exact XOR
  checksum, ≤80 characters excluding newline, LF/CRLF and ≤4,096
  sentences. Return original ordinal, talker,sentence,fields (literal
  strings including empties). No coordinate interpretation, fix quality,
  clock/location accuracy or live device collection.
* `image.decode_pbm_bitmap@1.0.0(data:string) -> object`: binary P4
  Netpbm, comments/whitespace before dimensions, one post-height
  separator (CRLF as one), positive dimensions, exact row-byte stride,
  ≤65,536 pixels. Return width,height,bits in top-down wire order
  (1 black,0 white); ignore unused row padding bits, no display.
* `image.decode_pfm_samples@1.0.0(data:string) -> object`: narrow raw
  PF/Pf three-line header (no comments/extension), positive width/
  height, nonzero exact decimal scale (bounded decimal grammar),
  sign indicates little/big endian, ≤4,096 channel samples,
  finite binary32 only. Normalize bottom-up wire rows to top-down.
  Return width,height,channels,endian, positive exact rational scale
  and samples {bits_hex,numerator,denominator}: bits of original raw
  float32 and exact rational value multiplied by absolute scale.
  No tone mapping, HDR rendering, color-profile or radiometric truth.
* `file.decode_au_pcm16_samples@1.0.0(data:string) -> object`: Sun AU
  .snd header, encoding 3 (big-endian signed linear PCM16), exact
  offset/data size (unknown size refused), skip opaque annotation,
  rate1–384000 Hz, 1–8 channels, complete frames ≤4,096, exact
  signed values. Return rate_hz,channels,frames in stored channel
  order, no normalization or playback.

Editable example:
```loom
loom 1;
formula inspect_saved_nmea;
input text: string;
let sentences = file.decode_nmea_sentences@1.0.0(text=$inputs.text);
output sentences=$steps.sentences;
```
