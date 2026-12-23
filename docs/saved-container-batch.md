# Saved container inspection

These six pure atoms use caller-supplied values only. Canonical standard
Base64 binary input ≤256 KiB decoded except newc CPIO (existing 1 MiB
archive cap); ASCII85 text ≤256 KiB. No file paths, network, writes,
extraction, payload execution, rendering or authenticity inference. Output
≤1 MiB compact JSON; malformed, canceled or oversized input refuses wholly.

* `image.inspect_gif_frames@1.0.0(data:string) -> object`: narrow GIF87a/
  GIF89a block framing, nonzero logical and frame rectangles, palette
  bounds, GIF89a graphic control/comment/application extensions, complete
  LZW subblock chains and terminal trailer. At most 1,024 frames. Plain
  text and unknown extensions, duplicate/unconsumed graphics controls,
  bad disposal bits, transparent index outside active palette, incomplete
  chains and trailing bytes refuse. Returns version, logical width/height,
  original-order frames with ordinal, rectangle, delay_centiseconds,
  disposal, nullable transparent_index, interlaced and compressed_bytes.
  Defaults when no graphics control: delay/disposal zero and null index.
  Does not decode LZW, verify pixel count or display content.
* `image.inspect_ico_directory@1.0.0(data:string) -> records`: ICO only,
  1–256 entries, non-overlapping in-bounds directory member regions;
  0 width/height interpreted as 256, strict reserved byte, PNG signature
  or recognized in-bounds DIB header size. Returns directory ordinal,
  width,height,colors,planes,bits_per_pixel,offset,bytes,kind. Sizes and
  dimensions are declarations, no member decode or cross-check; exact
  shared member aliases are conservatively refused.
* `file.inspect_ogg_pages@1.0.0(data:string) -> records`: OggS version 0
  page framing, legal flag bits, lacing lengths and full non-reflected
  Ogg polynomial CRC, ≤1,024 pages. Returns ordinal, byte offset,
  serial, sequence, granule_le_hex (exact eight wire bytes in lowercase
  hex, including all-ones sentinel), continued/bos/eos, segments,
  payload_bytes and crc32. Does not decode packets/codecs, check page
  continuity or infer timestamps.
* `file.inspect_pcap_records@1.0.0(data:string) -> object`: classic pcap
  (not pcapng), both endian and microsecond/nanosecond magic, version
  2.4, narrow zero-reserved global fields, snaplen nonzero, 16-bit
  link type without extensions. Each record exact timestamp fraction
  bound, captured≤snaplen and ≤original, complete payload framing.
  Returns resolution,snaplen,link_type and original-order records with
  ordinal, unsigned seconds and fraction as int64, captured/original
  bytes. At most 1,024 records; no packet payloads, addresses, decoding,
  capture, or clock truth.
* `encoding.ascii85_decode_bytes@1.0.0(text:string) -> string`: strict
  Adobe <~...~> frame, digits ! through u, aligned z shorthand, ASCII
  space/tab/CR/LF/form-feed inside frame, final partial group 2–4
  digits padded with u, reject overflow beyond uint32, lone digit,
  outside bytes or unsupported shorthand. Output canonical standard
  Base64, decoded cap 256 KiB. No claim that source text is canonical.
* `archive.cpio_newc_content_manifest@1.0.0(data:string) -> records`:
  reuse strict existing SVR4 newc profile (070701, safe unique names,
  regular files with link count one and directories, zero alignment
  and trailer). Hash actual regular member bytes; directory hash null.
  Return path,kind,bytes,sha256 in literal path order, ≤1,024 entries.
  Hash computed on supplied bytes only, no extraction or signature.

Example: inspect a saved GIF without opening or rendering, with the
complete frame inventory as typed output:

```loom
loom 1;
formula review_saved_gif;
input data: string;
let report = image.inspect_gif_frames@1.0.0(data=$inputs.data);
output report=$steps.report;
```
