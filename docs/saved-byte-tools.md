# Saved byte and marker tools

These six v1.0.0 operations are pure. They process caller-supplied input
only; no file access, device commands, external requests, encoding guesses
or claims about where bytes came from. Binary inputs are canonical padded
standard Base64, at most 128 KiB decoded each. Offsets are zero-based.

- **binary.diff_changed_byte_ranges(before,after:string) → object**:
  compares at equal offsets, with unequal-length tails counted as changed.
  Reports input lengths and maximal half-open changed ranges. Not an edit
  script, alignment or semantic equivalence claim.
- **binary.decode_fixed_integer_words(data:string,width:int64,signed:bool,
  endian:string) → records**: exact decimal words at byte offsets using
  width 1, 2, 4 or 8, explicit little/big order and signed two's complement
  when requested. Refuses partial words. Decimal strings preserve uint64.
- **binary.find_zero_byte_runs(data:string,minimum:int64) → records**:
  returns maximal half-open all-zero ranges that meet the positive minimum
  length. A returned zero range is not proof of unused space or removable
  padding.
- **binary.audit_crc32_frames(data:string,frames:records,endian:string) →
  object**: caller supplies in ascending disjoint order {start:int64,
  payload_bytes:int64}. Adjacent four bytes are the stored IEEE CRC-32 in
  explicit little/big order. Counts supplied frames and mismatch ordinals.
  Does not emit payload, checksum or authentication claims.
- **text.audit_saved_conflict_markers(text:string) → object**: exact
  line-initial seven-character conflict markers; optional diff3 base,
  one separator, closing marker. Delimiting labels are not returned.
  Returns marker ordinals for closed regions; rejects orphan, duplicate
  or nested structural markers instead of guessing. Marker-like prose
  can match this lexical profile; this does not resolve a conflict.
- **binary.inspect_unicode_bom(data:string) → object**: recognizes exact
  UTF-8, UTF-16 BE/LE, UTF-32 BE/LE byte signatures at offset zero
  (longest first); gives nullable BOM name and payload start. Does not
  decode or validate the remaining bytes. No BOM is not an encoding claim.

Word, range, frame and conflict outputs are capped at 512; conflict
input is valid UTF-8, ≤128 KiB and ≤4096 lines. Over-limit or malformed
input fails without partial results.
