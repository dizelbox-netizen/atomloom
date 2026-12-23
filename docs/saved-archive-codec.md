# Saved ar members, raw PSD composite, and LZ4 block codec

Pure supplied values and bytes only. No filesystem extraction, path access,
binary execution, rendering or external action. Canonical padded Base64,
raw input/output ≤256 KiB (compressed LZ4 bound + block overhead), JSON
≤1 MiB, whole refusal/cancellation.

* `archive.decode_ar_members(bytes_base64)` /
  `archive.encode_ar_members(records)`: narrow simple SysV ar archive
  (`!<arch>\n`, 60-byte headers, short portable names ≤15 chars ending slash
  on wire, decimal mtime/uid/gid/size, octal mode, odd-member LF padding).
  No special/symbol/long-name/thin archives or paths; literal metadata
  nonnegative exact integers, writer fixed field widths. Ordered raw
  member rows `{name,mtime,uid,gid,mode,data_base64}`, ≤4096 members,
  duplicate names preserved, no extraction or ownership changes.
* `image.decode_psd_raw_samples(bytes_base64)` /
  `image.encode_psd_raw_samples(image)`: PSD v1 with reserved bytes zero,
  uncompressed 8-bit grayscale (1 channel) or RGB (3 channels), empty
  color mode/resource/layer sections, exact composite planar bytes. Object
  `{width,height,channels,samples_base64}` in interleaved row-major order,
  ≤65536 samples. No layers, color-management, RLE or rendering.
* `encoding.lz4_block_decode_bytes(bytes_base64,expected_size)` /
  `encoding.lz4_block_encode_bytes(bytes_base64)`: raw LZ4 block (not frame),
  explicit expected expanded size 0..256 KiB, literal/match token nibbles,
  length extension bytes, 16-bit little-endian nonzero backreferences and
  overlap copies bounded by expected size. Final sequence literal only,
  final ≥5 literals and last match starts ≥12 bytes before end if matches
  exist. Encoder deterministic greedy four-byte-match dictionary, offsets≤65535,
  canonical terminal literal sequence. Empty block encoded as zero token;
  no checksum/framing/stream concatenation or automatic size guessing.

Editable archive and LZ4 formulas and independent byte oracles under
`examples/saved-archive-codec`.
