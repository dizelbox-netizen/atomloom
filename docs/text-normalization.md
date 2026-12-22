# Explicit text normalization

These atoms are locale-independent, pure, and compose in a visible
formula. They operate on UTF-8 text, not external sources:

- `text.lower` applies Go's Unicode lowercase mapping. It does not strip
  accents, normalize canonically equivalent sequences or perform
  locale-specific transliteration.
- `text.split_exact` separates on a nonempty literal string. Adjacent,
  leading and trailing separators preserve empty fields; it does not
  trim or silently omit them. There can be at most 4,096 fields.
- `text.regex_replace_literal` applies a bounded Go regular expression
  and uses the replacement verbatim. For example, `$1` stays `$1` and
  is not expanded from a capture. Up to 4,096 matches are supported.

Inputs and transformed text are bounded to 256 KiB; regex and separator
lengths have tighter limits. [The fixture](../examples/text-normalization/)
turns an inconsistent warehouse label into normalized fields without
embedding domain rules inside a private helper.
