# Saved encoding writers
Five pure v1 string-returning operations for already supplied text or bytes; no filesystem/network, sniffing, charset negotiation, or normalization. No partial results. Byte inputs and byte-returning outputs use canonical padded standard Base64. Raw input bytes and UTF-8 text inputs are capped at 64 KiB; hex decoder source allows 128 KiB for the same decoded cap. Use only with payloads that may be returned verbatim in another encoding, not as a redaction mechanism.

| Atom | Arguments | Exact output |
|---|---|---|
| `encoding.utf32_encode` | `text:string, endian:string` | `little` or `big` UTF-32 codepoints, with the selected BOM even for empty text, ≤64 KiB including BOM. An input U+FEFF is retained as a codepoint after the BOM. |
| `encoding.windows1251_encode` | `text:string` | Strict CP1251, cannot emit undefined 0x98, rejects unmappable characters rather than replacing or transliterating. |
| `encoding.ascii85_encode_bytes` | `data:string` | Adobe framing `<~…~>`, standard compact zero blocks, partial tuple, no line wraps. Not Z85. |
| `encoding.hex_encode_bytes` | `data:string` | Lowercase contiguous two-digit hex, preserving leading zeros. |
| `encoding.hex_decode_bytes` | `text:string` | Only lowercase contiguous even-length hex, no whitespace/prefix/sign, empty permitted. Returns canonical Base64. |

Independent goldens come from Python stdlib for UTF-32, CP1251, and Adobe ASCII85, and direct byte arithmetic for hexadecimal. Existing decoder behavior is unchanged.
