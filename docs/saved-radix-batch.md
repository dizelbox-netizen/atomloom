# Strict portable byte encodings

Six pure codecs work only on explicit supplied values; byte input and
byte output use canonical padded standard Base64. No file/network
access, auto-detection, redaction, external identities, payment or
cryptocurrency operations. Invalid, oversized or canceled calls
return no partial output. Empty inputs map to empty outputs.

* `encoding.base32_encode_bytes@1.0.0(data:string) -> string`: RFC4648
  standard alphabet A–Z/2–7, uppercase and '=' padding, 64 KiB decoded input.
* `encoding.base32_decode_bytes@1.0.0(text:string) -> string`: exact
  canonical uppercase padded standard Base32, reject nonzero tail bits
  by exact re-encoding comparison, whitespace/lowercase/missing or extra
  padding refused. Decoded cap 64 KiB, returns Base64.
* `encoding.base58btc_encode_bytes@1.0.0(data:string) -> string`: generic
  Base58 byte radix using 123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz,
  leading zero bytes represented by one '1' each (no extra leading digit);
  bounded integer conversion, decoded input cap 4,096 bytes. No checksum,
  network/address type or payment semantics.
* `encoding.base58btc_decode_bytes@1.0.0(text:string) -> string`: strict
  exact alphabet, each leading '1' restored as one zero byte, no spaces,
  prefixes or ignored characters; decoded cap 4,096 bytes (checked
  during multiplication). Canonical Base64 result; no Base58Check.
* `encoding.windows1252_encode@1.0.0(text:string) -> string`: strict
  Windows-1252, UTF8 source ≤64 KiB, ASCII and U+00A0–U+00FF direct,
  defined middle-range punctuation mapping. Unmappable characters
  refused rather than replacement or transliteration.
* `encoding.windows1252_decode@1.0.0(data:string) -> string`: strict
  Windows-1252 byte mapping, undefined 81/8D/8F/90/9D refused; preserves
  all admitted characters including NUL. Decoded input ≤64 KiB.

Example checks byte round-trip through Base32:

```loom
loom 1;
formula inspect_base32_roundtrip;
input data: string;
let encoded = encoding.base32_encode_bytes@1.0.0(data=$inputs.data);
let restored = encoding.base32_decode_bytes@1.0.0(text=$steps.encoded);
output encoded=$steps.encoded;
output restored=$steps.restored;
```
