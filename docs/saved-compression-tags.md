# Saved Snappy, PackBits byte codecs and ID3v1 tag interchange

Pure caller-supplied bytes and typed metadata, no live I/O, rendering or
playback. Canonical padded Base64, raw bytes ≤256 KiB; compressed bytes
separate bounded overhead caps; JSON ≤1 MiB, whole rejection/cancellation.

* `encoding.snappy_block_decode_bytes(bytes_base64)` /
  `encoding.snappy_block_encode_bytes(bytes_base64)`: raw Snappy block
  (not framed stream), canonical uncompressed-length varint, literal tags
  including extended length, COPY_1/2/4 offsets and overlap copies, exact
  expected output length/consumed input. Writer deterministic greedy
  four-byte-match dictionary with COPY_2, ≤65535 offset and chunked copies,
  canonical literal lengths. No framing/checksum or decompression beyond
  declared capped size.
* `encoding.packbits_decode_bytes(bytes_base64,expected_size)` /
  `encoding.packbits_encode_bytes(bytes_base64)`: PackBits byte run/literal
  codec, signed control −127..−1 repeat 2..128 of next byte, 0..127 literal
  1..128, −128 no-op. Explicit exact expected size, all input consumed.
  Writer deterministic threshold ≥3 for repeat, canonical non-no-op output,
  literal segments ≤128. No TIFF scanline or image interpretation.
* `file.decode_id3v1_tag(bytes_base64)` /
  `file.encode_id3v1_tag(tag)`: exact standalone 128-byte ID3v1 tag
  (not full media file), TAG signature, Latin-1 printable fields title/
  artist/album 30 bytes, year empty or four digits, comment 30 bytes or
  v1.1 28 bytes plus zero/track1..255, genre raw uint8. Object
  `{title,artist,album,year,comment,track,genre}` with null absent track.
  Reader strips trailing NUL/ASCII spaces, rejects interior controls;
  writer canonical zero padding, no trailing ASCII spaces in supplied text,
  no unsupported Unicode or genre inference.

Editable PackBits and ID3v1 formulas and independent both-DSL byte/copy
oracles under `examples/saved-compression-tags`.
