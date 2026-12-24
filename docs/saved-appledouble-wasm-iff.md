# Inspect and rebuild saved binary section envelopes

Six pure local codecs preserve ordered byte payloads in a strict, bounded profile of three published binary formats. No paths, files, system calls, loading, linking, execution, or security adjudication occur. Use standard canonical padded base64 for binary data, including the empty string for zero bytes. Raw input/output limit is 256 KiB; each list has at most 4096 entries. Malformed input, extra keys, invalid IDs or non-canonical binary framing refuse atomically.

| Atoms | Structured value |
|---|---|
| `file.decode_appledouble_entries` / `file.encode_appledouble_entries` | `entries: records`, each `{id: int64, data_base64: string}` |
| `file.decode_wasm_core_sections` / `file.encode_wasm_core_sections` | `sections: records`, each `{id: int64, data_base64: string}` |
| `file.decode_iff_form_chunks` / `file.encode_iff_form_chunks` | `document: object`, `{form_type: string, chunks: records}`, each chunk `{id: string,data_base64: string}` |

All decode operations accept the single port `data: string`, and all encode operations return a base64 string. Examples under `examples/saved-appledouble-wasm-iff` can be opened in Studio or invoked by CLI. The independent checker uses Python struct/arithmetic and runs both text and portable JSON DSL with fixture bytes and refusals.

## AppleDouble version 2 (RFC 1740)

The v2 magic and version are big-endian 0x00051607 and 0x00020000. This canonical contiguous profile has 16 zero filler bytes, one uint16 entry count, and each entry-table row has uint32 ID, offset, length. Entry payloads follow in table order, exactly contiguous; no trailing data, gaps or overlap. ID 0 is reserved; ID 1 (data fork) is not AppleDouble; duplicates refused. IDs 2..4294967295 and arbitrary opaque entry payloads preserved, including empty entries. File-system metadata semantics, alternate packing, AppleSingle and resource-fork internals are outside scope.

## WebAssembly core binary v1 section envelope

The header is 00 61 73 6d 01 00 00 00. Every section has a one-byte ID and a canonical unsigned 32-bit LEB128 payload length, followed by opaque bytes. Custom sections (ID 0) may repeat anywhere. Standard IDs 1..11 are unique, ordered; data count (ID 12) goes after element and before code/data. No unknown extension IDs or nonminimal length encoding in this profile. The operations are envelope codecs, not a WebAssembly module semantic validator, compiler or runtime; they do not decode custom-section names, instruction streams, or types. Payload bytes may be inspected separately but are never executed.

## EA IFF FORM

Top-level four-byte FORM, big-endian uint32 length of its contained data (including form type), then four-character form type. Each immediate chunk is a four-character ID, uint32 byte length, payload, and one zero padding byte for odd payload lengths. Four-character codes are ASCII printable, including spaces; lengths exclude padding. Chunks preserve order, repeated IDs and empty payloads. Nested chunks, image/audio pixel/sample semantics and other container variants are not interpreted. Parent size must match exactly; trailing data and nonzero padding refused.
