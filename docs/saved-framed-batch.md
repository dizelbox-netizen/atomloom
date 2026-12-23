# Saved mboxrd, AIFF PCM16 and netstring framing

Pure operations over supplied bytes or typed values only. No mail access,
message transmission, playback, device access or network connection. All
byte interfaces canonical padded Base64. Input/serialized raw bytes ≤256
KiB, JSON output ≤1 MiB, whole refusal, cancellation.

* `file.decode_mboxrd_messages(bytes_base64)` /
  `file.encode_mboxrd_messages(records)`: narrow LF-only mboxrd byte framing.
  Literal ASCII printable envelope `From sender date-text`, ≤1024 bytes,
  nonempty sender/date; no date validation. Each message nonempty LF-terminated,
  no CR, raw bytes otherwise opaque. At start of each message line, mboxrd
  adds one > before any zero-or-more > followed by From+space; reader removes
  one > from quoted lines and treats unquoted From+space as envelope boundary.
  Exact message bytes preserved; no header parsing, mail delivery or inference
  about message authorship. ≤4096 messages/32768 lines. Records
  `[{envelope,message_base64}]`; empty mailbox allowed.
* `file.decode_aiff_pcm16_samples(bytes_base64)` /
  `file.encode_aiff_pcm16_samples(audio)`: narrow standard AIFF (not AIFC),
  FORM exact length, COMM (18 bytes) immediately followed by SSND with zero
  offset/blocksize; no extra chunks. PCM16 big-endian signed interleaved
  samples, channels 1..8, integral sample rate 1..384000 encoded in normalized
  80-bit extended format exactly, frames nonnegative, exact sample count,
  ≤16384 samples. Object `{channels,frames,sample_rate,samples}`; no
  resampling, playback, compression or synthesis.
* `file.decode_netstring_sequence(bytes_base64)` /
  `file.encode_netstring_sequence(items)`: ordered canonical netstrings:
  decimal byte length (no leading zero except zero), colon, exact arbitrary
  bytes, comma. Empty item and empty sequence allowed, ≤8192 items. Output
  array of canonical Base64 strings; no network protocol or textual decoding.
  Malformed length/terminator/missing payload refuses entire request.

Editable mailbox and AIFF formulas with independent byte/framing oracle under
`examples/saved-framed-audit`.
