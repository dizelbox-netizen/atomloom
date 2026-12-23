# Saved document/media metadata profiles

All six pure atoms accept caller-supplied canonical standard Base64
`data:string`, decoded ≤256 KiB, return an object with compact JSON
≤1 MiB. Inspect bounded header geometry and framing only, never open
files, extract, render, execute, decode media, play music, or infer
truth or authenticity. Malformed or canceled input refuses wholly.

* `audio.inspect_flac_metadata@1.0.0`: native fLaC magic, first/unique
  34-byte STREAMINFO, legal declared sample/block/frame sizes, channels,
  sample rate and bit depth; metadata block types 0–6 and contiguous
  lengths, final flag. ≤1,024 blocks. Returns streaminfo min/max block
  samples, min/max frame bytes, sample_rate, channels, bits_per_sample,
  total_samples; blocks (type, offset, bytes, last) and remaining_bytes.
  Zero declared frame size/sample total may mean unknown. Does not
  parse other metadata/audio frames or check STREAMINFO MD5.
* `audio.inspect_id3v2_frames@1.0.0`: narrow ID3 v2.3.0/2.4.0 tag with
  zero header/frame flags (no extended header, unsynchronization,
  footer, encryption/compression), exact synchsafe tag size and v2.4
  frame size (big-endian v2.3), four uppercase alphanumeric ID,
  positive bounded lengths, zero padding. ≤1,024 frames. Returns major,
  tag_bytes (excluding header), padding_bytes, remaining_bytes,
  frames with ID, header byte offset and payload size. No frame contents
  or audio decode; repeated IDs preserved.
* `image.inspect_tiff_ifds@1.0.0`: classic TIFF 42, both endian, nonzero
  first IFD, aligned bounded noncyclic next-IFD chain ≤128 directories
  with ≤1,024 total fields; sorted unique tag IDs, classic field types
  1–12, nonzero counts, exact type-width multiplication, values larger
  than four bytes have in-bounds aligned offsets, no overlap with
  directories; directories cannot overlap. Returns endian and ifds
  with byte offset and per-field tag,type,count,bytes,value_offset
  (null for inline). No traversal of Exif/SubIFD or strip offsets from
  values, no value/pixel decode or BigTIFF.
* `file.inspect_midi_tracks@1.0.0`: Standard MIDI File MThd length 6,
  format 0–2, nonzero tracks (exactly one for format0), declared PPQN
  positive or supported SMPTE negative frame code (-24/-25/-29/-30)
  with nonzero ticks/frame, exact sequence of MTrk chunks, ≤1,024 tracks,
  no trailing bytes. Returns format, timing (kind and exact timing
  fields), tracks with ordinal, header offset and byte size. Does not
  validate event grammar, running status, end-of-track event or tempo,
  decode instruments or playback.
* `image.inspect_psd_sections@1.0.0`: Photoshop PSD version1 only,
  reserved bytes zero, bounded declared dimensions/channels, supported
  depth/color mode, exact length-framed color-mode, image-resource and
  layer-mask sections, image-data compression code 0–3. Returns width,
  height,channels,depth,color_mode,compression and four ordered section
  data offsets/byte counts. No interpretation of resource/layer contents
  or compression; image-data bytes may be empty and are not validated,
  no PSB.
* `archive.inspect_7z_start_header@1.0.0`: 7z signature and version
  0.0–0.4, CRC32 of 20-byte start header, exact in-bounds next-header
  relative offset and length with matching CRC32, no trailing bytes.
  Returns version_minor, next_header_offset (absolute), next_header_bytes,
  start_header_crc32,next_header_crc32. No next-header interpretation,
  encryption/decompression, archive member claims or extraction.

Example: inspect a saved MIDI file's container structure before proposing
a later independent event-decoder formula:

```loom
loom 1;
formula review_saved_midi;
input data: string;
let report = file.inspect_midi_tracks@1.0.0(data=$inputs.data);
output report=$steps.report;
```
