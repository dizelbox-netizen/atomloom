# Saved binary container framing

Pure supplied bytes or typed rows only. No file access, media rendering,
network capture or packet replay/inspection beyond byte framing. Canonical
padded Base64, raw ≤256 KiB, JSON output ≤1 MiB, whole rejection/cancellation.

* `file.decode_iso_bmff_boxes(bytes_base64)` /
  `file.encode_iso_bmff_boxes(records)`: top-level ISO BMFF box framing,
  ≤4096 boxes, four printable ASCII type bytes, 32-bit size (including 8
  header bytes), large size marker 1 and exact 64-bit size (16-byte header),
  zero size for final-to-EOF box. Rows
  `{type,size_mode,data_base64}`, mode 32/64/rest strings; UUID box requires
  at least16 payload bytes for user type, preserved as part of opaque
  payload. Strict extent sizes; no nested/media schema validation.
* `file.decode_ebml_elements(bytes_base64)` /
  `file.encode_ebml_elements(records)`: EBML variable-length marker IDs
  (1..4 byte shortest valid nonreserved ID) and known-size VINT (1..8 bytes,
  unknown-size all-ones refused; exact selected width preserved). ≤4096
  sequential elements. Rows `{id_hex,size_bytes,data_base64}` with lowercase
  ID hex and opaque payload. No nested Matroska/document interpretation.
* `file.decode_pcapng_enhanced_packets(bytes_base64)` /
  `file.encode_pcapng_enhanced_packets(capture)`: restricted pcapng one
  Section Header Block (version1.0, unknown section length, no options),
  little/big endian, ≤256 Interface Description Blocks before ≤4096
  Enhanced Packet Blocks. No other blocks/options; exact duplicated block
  lengths, 4-byte alignment and zero packet padding, known interface,
  captured bytes ≤original/snap length (snap0 unlimited). Object
  `{endian,interfaces:[{link_type,snap_length}],packets:[{interface,
  timestamp_ticks,original_length,data_base64}]}`. Raw uint64 timestamp
  canonical decimal string, no time-unit conversion or packet semantics.
  Capture length derived from opaque bytes; original length uint32.

Editable BMFF/pcapng formulas and independent byte-level both-DSL checker
under `examples/saved-container-frames`.
