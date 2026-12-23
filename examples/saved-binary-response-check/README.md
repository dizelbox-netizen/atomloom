# Compare actual saved binary body length and digest

The example receives already captured raw body bytes as canonical padded
standard Base64, a caller-supplied nonnegative expected byte count, and a
caller-supplied saved Content-Digest string.

The generic atom `digest.sha256_base64` decodes the bytes without converting
them to text. It returns `bytes` (exact decoded length, int64), `sha256`
(lowercase hexadecimal of raw 32-byte SHA-256), and `sha256_base64`
(canonical padded standard Base64 of those 32 digest bytes). Empty input
is valid and hashes the empty byte sequence. Maximum 256 KiB decoded bytes,
with encoded size and exact padding-adjusted decoded size checked before
allocation. Noncanonical padding bits, whitespace, URL-safe Base64, invalid
alphabet, and oversized input reject without output. The bytes are never
interpreted as UTF-8 or returned.

The transparent formula asserts a nonnegative expected byte count, computes
the digest and length, and uses ordinary text/logic operations to construct
the exact canonical single string `sha-256=:BASE64_DIGEST:`. This example
deliberately compares that exact string; it is not a general Content-Digest
structured-field parser and does not accept alternative header spellings or
lists. It returns separate `length_matches` and `digest_matches`, plus
`matches` (both). A malformed or different expected string simply does not
match this policy; malformed body Base64 or negative length rejects without
result. It does not assert that the saved bytes are the actual HTTP content
or a complete response.

The fictional sample contains raw NUL, FF, 80 and other octets and is not
valid UTF-8. Changing one byte without changing length leaves length_matches
true but digest_matches false. Changing only expected length leaves digest
match true and length match false. No headers are fetched, no files opened,
no decompression performed. A matching supplied hash is equality evidence
against a caller-provided digest, not authenticity, signature validation,
provenance, malware safety, authorization, or permission to act.

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input.json
python3 check.py /absolute/path/to/atomloom --expected-cli-sha256 CLI_SHA256
```

The independent Python harness hashes literal raw bytes with hashlib and
checks both DSL forms, exact cap, no-output refusals, and mismatches.
