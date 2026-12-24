# Saved envelope codecs: RIFF, SMPTE KLV, RFC 4571

These six pure operations exchange canonical RFC 4648 padded Base64 of saved bytes. No HTTP/TCP connection, packet capture, media decoder, metadata registry lookup, content execution, or file write is performed. Every reader preserves sequence and duplicate records. Writers accept closed records and emit exact native-format bytes; no synthesized external packet or media validity claim. Shared bounds: entire encoded or decoded binary envelope ≤262,144 bytes, ≤4,096 records, JSON result ≤1 MiB; no partial output on error or cancellation.

| Atom pair | Input to encoder / result of decoder |
|-----------|----------------------------------------|
| `file.{encode,decode}_riff_form_chunks` | `document`: object with `form_type` four printable ASCII characters; `chunks`: records `{id: four printable ASCII chars,data_base64:string}`. |
| `file.{encode,decode}_smpte_klv_triplets` | `triplets`: records `{key_hex:string,data_base64:string}`, lower-case 32-character hexadecimal key with 06 0E 2B 34 prefix. |
| `file.{encode,decode}_rfc4571_frames` | `frames`: records `{data_base64:string}`. A zero-length frame is represented by an empty string. |

Decoders all take one `data:string`; encoders return a string. All use version 1.0.0.

* **RIFF**: Microsoft/IBM Resource Interchange File Format canonical simple little-endian RIFF envelope: signature, uint32 size of remaining bytes, form type, then FourCC/uint32 payload length/payload/zero pad for odd length. Refuses RIFX, RF64, wrong lengths, trailing data and nonzero pad. Nested LIST and any media-specific contents are opaque. An arbitrary form type is not evidence of valid WAVE/AVI payloads.
* **KLV**: SMPTE ST 336 restricted universal-label key/length/value stream: 16-octet key with UL prefix, minimal definite ASN.1 BER length (short or 1–4 octet long form), exact opaque value. Rejects indefinite, nonminimal or truncated lengths. Repeated keys and empty values permitted. Neither UL registry membership nor the internal value schema is validated. Fixed-size nonminimal BER encodings and local sets are outside profile.
* **RFC 4571**: stored stream framing with two-octet network-order unsigned LENGTH followed by exactly that number of opaque bytes, 0–65,535. Zero-length frames are preserved. The codec does not claim that nonempty payloads contain semantically valid RTP or RTCP headers or that the sender is authorized.

Examples in `examples/saved-riff-klv-rfc4571` show reversible formulas. After building the native CLI, invoke `python3 -B examples/saved-riff-klv-rfc4571/check.py /absolute/path/to/atomloom CLI_SHA256` to verify independent struct/BER bytes, caps, duplicate/order preservation, malformed data refusals and portable/text DSL equality. Tests use constructed local records only.
