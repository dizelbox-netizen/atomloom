# Saved raw DEFLATE, LZW and OpenPGP ASCII armor

Pure supplied values/bytes only. No network, file access, encryption,
decryption, signing, key generation, signature verification, or execution.
Canonical padded Base64 byte inputs/outputs. Raw bytes ≤256 KiB, compressed
bounds include format overhead, JSON ≤1 MiB, exact expected expanded sizes,
whole refusal and cancellation.

* `encoding.deflate_raw_decode_bytes(bytes_base64,expected_size)` /
  `encoding.deflate_raw_encode_bytes(bytes_base64,level)`: RFC1951 raw
  DEFLATE only, no zlib/gzip wrapper, explicit exact expected expanded
  size; single complete stream and no trailing whole bytes. Standard
  compressor level −2..9 (Huffman-only, default, stored or compression
  levels). Compression byte layout depends on compressor implementation;
  decoded content must match exactly.
* `encoding.lzw_raw_decode_bytes(bytes_base64,expected_size,bit_order,literal_width)` /
  `encoding.lzw_raw_encode_bytes(bytes_base64,bit_order,literal_width)`:
  standard clear/end code raw LZW stream, order lsb/msb, literal width2..8,
  bytes must be below 2^width on writing. Exact expanded size, complete
  stream and no trailing whole bytes; end-byte padding bits are not
  interpreted. No TIFF/GIF/container framing or TIFF early-change variant.
* `encoding.openpgp_armor_decode_bytes(text)` /
  `encoding.openpgp_armor_encode_bytes(document)`: restricted ASCII armor
  BEGIN/END matching PGP MESSAGE, PGP SIGNATURE or PGP PUBLIC KEY BLOCK;
  ordered allowed Version/Comment/Charset/Hash header records (≤32,
  values ≤1024 printable ASCII), required blank separator, canonical padded
  Base64 in lines of64 except final, nonempty opaque body, required CRC24
  integrity checksum, LF/CRLF on read and LF on write. Object
  `{label,headers:[{name,value}],body_base64}`. No private-key armor or
  cryptographic validation; CRC is corruption detection only.

Editable DEFLATE and armor formulas and independent Python raw-zlib,
bit-code and CRC24 oracles under `examples/saved-compression-armor`.
