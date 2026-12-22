# Unicode words and context windows

Use `text.word_spans@1.0.0` with `text: string` for records with
`word`, `start_byte` and `end_byte`. Offsets are zero-based and half-open
into the original UTF-8 text. A word is a maximal sequence of Unicode
letters and numbers, with combining marks allowed only after a word
has started. Whitespace, punctuation, stand-alone marks and emoji are
separators. This is not locale-specific or grapheme segmentation.

`text.word_frequency@1.0.0` returns `{word,count}` in lexical UTF-8 byte
order. It distinguishes case and canonical spellings; nothing is
normalized. `text.word_windows@1.0.0` also takes `width: int64` (1–64).
Its `{text,start_byte,end_byte}` records are sliding windows of exactly
that many words, preserving the original separators between them.
A width greater than the word count yields an empty result.
All three are pure, with a 256 KiB input, 4,096 word and 1 MiB output cap.

```sh
go run ./examples unicode-word-context
```

## Locate exact literals and redact only selected spans

`text.find_literal_spans@1.0.0` takes `text` and a nonempty `needle`.
It finds exact case-sensitive literal matches, left to right without
overlap, and returns only `start_byte` and `end_byte` for each match.
It neither tokenizes nor normalizes the text.

`text.redact_spans@1.0.0` takes `text`, `spans` and a replacement
`marker` (which may be empty). The ranges are half-open UTF-8 byte
offsets in the original, unchanged text. Ranges may be given in any
order. Their endpoints must be code-point boundaries; empty, duplicate
or overlapped ranges are rejected. Adjacent ranges are allowed.

The `literal-span-review` example finds two ranges in `сыр / сыр`
and replaces only the first. The atom does not detect personal data
or bind offsets to a source version. Do not reuse approved coordinates
after editing the text. Input and output text are capped at 256 KiB,
the literal and marker at 4 KiB, and the span count at 4,096.
