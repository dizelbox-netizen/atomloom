# Exact signed mono PCM16 sample summary

`audio.wav_pcm16_mono_summary@1.0.0 {data:string} → object` reads only the
existing fixed RIFF/WAVE PCM16 profile and additionally requires mono. Input is
canonical padded standard Base64 with no whitespace. Decoded files are at most
1 MiB and use a 44-byte fixed header, PCM format 1, a 16-byte `fmt ` body and a
single `data` chunk, with internally consistent lengths, frame alignment and
byte rate. The supported integer rate is 8,000 through 192,000 Hz. Ancillary
chunks, format extensions, stereo, extra bytes and incomplete frames are not
supported. This is a narrow local profile, not general WAVE decoding.

The output uses signed int64 values, except where fields explicitly permit null:

- `rate_hz` and `sample_count`; one sample per frame in mono.
- `duration_seconds`: `{numerator: sample_count, denominator: rate_hz}`
  in seconds, not reduced or rounded. Zero samples give 0/rate.
- `first_sample`, `last_sample`, `min_sample`, `max_sample`: exact signed
  PCM values; all are null for zero samples.
- `peak_abs`: 0 for empty, otherwise maximum magnitude (up to 32768).
- `sample_sum`: signed sum of the PCM values, 0 for empty.
- `negative_full_scale_count` counts exactly -32768; `positive_full_scale_count`
  counts exactly 32767. These are discrete sample observations, not proof of
  analog clipping, recording quality, or physical sound pressure.

No media source, hardware, audio rendering, network, or file is opened by
the atom. There is no inference, format conversion, normalization, or sample
output stream. The existing info, clip and window-level APIs are unchanged.
