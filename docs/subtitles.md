# Strict local SRT interchange

`srt.decode@1.0.0` accepts `text: string` and returns ordered records
with exactly `start_ms`, `end_ms` and `text`. The supported input is
UTF-8 with optional BOM and LF or CRLF line endings, sequential
one-based cue indices, and exact interval lines such as
`00:00:00,500 --> 00:00:02,000`. Durations must be positive, ordered
and nonoverlapping; touching endpoints are allowed.

`srt.encode@1.0.0` takes those records, regenerates the cue indices,
and emits UTF-8 text with LF, a single blank line between cues and a
terminal line break. Empty text round-trips as an empty cue set.
The maximum timestamp is 99:59:59,999. Unsupported positional headers,
bare CR, malformed times, blank cue lines and disallowed controls
are rejected. Text, including strings that look like markup, is
literal. There is no rendering, speech recognition, file write or I/O.

Both operations allow at most 1,024 cues and 256 KiB document size.
Each cue body is limited to 8 KiB and 64 lines.

```sh
go run ./examples literal-subtitle-roundtrip
```
