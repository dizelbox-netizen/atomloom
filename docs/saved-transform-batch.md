# Saved data transforms

Six pure transforms accept only explicit supplied text/bytes (canonical
standard Base64 for binary ports), never filesystem paths, execution,
rendering, playback, or external data. Compact JSON output ≤1 MiB;
malformed, oversized and canceled input refuses wholly.

* `worksheet.decode_dbf_records@1.0.0(data:string) -> records`: reuse
  strict classic dBASE III schema profile on ≤256 KiB decoded bytes,
  C/N/L/D fields only. Read every row in original order (including deleted
  rows, explicit boolean deleted and zero-based ordinal). C is printable
  ASCII with right spaces removed, blank→empty string; N blank→null,
  optional sign, digits, exactly declared fractional digits when decimal
  width >0, parse exact signed int64 (scale zero) or object
  {minor:int64,scale:int64} (fixed decimal, no rounding). L recognizes
  T/Y and F/N case-insensitively, blank or ?→null; valid Gregorian
  YYYYMMDD→ISO date string, blank→null. Non-ASCII/codepage values,
  malformed flags/types/values refuse even in deleted rows. ≤4,096 rows
  and ≤65,536 row×field cells. No memo, codepage guessing or mutation.
* `audio.wav_pcm16_decode_samples@1.0.0(data:string) -> object`: reuse
  exact canonical WAV PCM16 profile (mono/stereo, 8–192kHz), ≤1 MiB input
  and ≤4,096 frames. Returns channels, rate_hz and frames, an array of
  arrays of exact signed int64 PCM16 values in source channel order.
  No normalization, resampling or playback.
* `file.decode_idx_integer_tensor@1.0.0(data:string) -> object`: IDX
  big-endian integer types unsigned byte, signed byte, signed short,
  signed int; rank 1–4, positive dimensions, product ≤65,536, exact
  total byte length and ≤256 KiB decoded. Return kind, shape, flattened
  row-major exact values; no floats or tensor execution.
* `encoding.quoted_printable_decode_bytes@1.0.0(text:string) -> string`:
  strict 7-bit printable ASCII with space/tab, uppercase =HH escapes,
  CRLF hard lines (retained) or =CRLF soft breaks (removed), no bare LF/
  CR, raw trailing whitespace, final dangling break or noncanonical
  hex. Physical encoded line ≤76 bytes; input ≤256 KiB; output canonical
  Base64 preserving arbitrary decoded bytes, no charset guessing.
* `encoding.uu_decode_bytes@1.0.0(text:string) -> string`: narrow
  traditional begin 3-octal-mode filename header, LF/CRLF lines,
  1–45-byte declared lengths, exact 4-character groups (space/backtick
  zero accepted), canonical zero discarded padding, explicit zero length
  line and end, no extra content. Filename/mode ignored entirely;
  no path interpretation or writing. ≤256 KiB text/decoded bytes;
  returns canonical Base64.
* `file.decode_midi_note_events@1.0.0(data:string) -> object`: strict
  SMF format0/1/2, MThd fixed timing fields PPQN or SMPTE, declared
  MTrk chunks (≤128), canonical ≤4-byte delta/length VLQs, channel
  running-status data, bounded meta and system-exclusive lengths,
  mandatory final end-of-track per track, no trailing bytes. ≤256 KiB
  decoded, ≤32,768 all events, ≤4,096 returned notes. Output format,
  timing, events in original track/order with zero-based track and
  all-event ordinal, accumulated local tick, zero-based channel,
  MIDI key/velocity, kind note_on/note_off (zero-velocity note-on becomes
  note_off). Skips other channel/meta/sysex payloads without interpreting
  them, no tempo integration, cross-track timeline merge, note pairing
  or playback.

Editable example for a small signed integer IDX sample:

```loom
loom 1;
formula review_saved_idx;
input data: string;
let tensor = file.decode_idx_integer_tensor@1.0.0(data=$inputs.data);
output tensor=$steps.tensor;
```
