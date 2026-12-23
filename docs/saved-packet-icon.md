# Saved Ogg packets, classic PCAP payloads and ICO bitmap data

Pure supplied bytes and typed values only. No packet capture, replay,
network access, media decoding/playback or rendering. Canonical padded
Base64, raw ≤256 KiB, JSON ≤1 MiB, whole rejection/cancellation.

* `file.decode_ogg_packets(bytes_base64)` /
  `file.encode_ogg_packets(stream)`: restricted Ogg version0 one logical
  stream, serial uint32, zero-based ascending page sequence, first BOS and
  final EOS, continuation flag and segment lacing, nonempty segment table,
  exact page CRC. Assembles complete packet data across pages, retains raw
  granule as canonical uint64 decimal string on last completed packet of
  each page when not all-ones; other packets null. Pages with no complete
  packet require all-ones sentinel. Object
  `{serial,packets:[{data_base64,granule_position}]}`, ≤4096 pages/packets.
  Writer canonical one packet per page (split long packets across pages,
  explicit zero-length lace for exact multiples of255); page layout may
  differ while packet data and granule metadata are preserved. No codec
  interpretation, stream chaining/merging, or timestamp conversion.
* `file.decode_pcap_packet_payloads(bytes_base64)` /
  `file.encode_pcap_packet_payloads(capture)`: classic PCAP2.4 little/big
  endian, micro/nanosecond magic, zero timezone/sigfigs, positive uint32
  snaplen, uint16 link type, exact captured packet payload and caplen≤snap/
  original length, timestamp seconds/fraction raw unsigned32 and valid
  fraction range. Object `{endian,resolution,snaplen,link_type,
  packets:[{seconds,fraction,original_length,data_base64}]}`, ≤4096 packets.
  No packet content parsing, timestamps conversion or replay.
* `image.decode_ico_rgba32(bytes_base64)` /
  `image.encode_ico_rgba32(image)`: restricted single-image ICO (not cursor,
  PNG, or multi-image), exact directory offset/length, 40-byte uncompressed
  DIB header with doubled positive height, 32-bit BGRA XOR and 1-bit AND
  mask bottom-up, width/height 1..256, ≤16384 pixels. Object
  `{width,height,rgba_base64,and_mask_base64}`: top-down row-major RGBA and
  top-down packed MSB-first AND rows padded to 32-bit stride, unused bits
  zero. Independent alpha and mask, no compositing or normalization except
  header metadata; writer canonical. No rendering.

Editable Ogg and ICO formulas with independent byte oracle under
`examples/saved-packet-icon`.
