# Decode a caller-supplied plain-text mail body

`mail.decode_plain_text_body@1.0.0` takes `{message:string}` and returns only a
plain body string. It is a strict, passive subset for explicitly supplied
local single-part messages, not a MIME reader, mail connector or renderer.

A bounded header section with consistent LF or CRLF and a blank separator is
required. Content-Type must be exactly text/plain with one explicit charset,
UTF-8 or US-ASCII, optionally quoted (case-insensitive, ordinary whitespace
allowed). There is no charset guessing; other media parameters are rejected.
MIME-Version may be absent or 1.0. Content-Disposition, if present, must
be bare inline. Relevant duplicate declarations are rejected, as are any
Content-Encoding, multipart/HTML, attachments and unsupported transfer modes.

Default or explicit 7bit validates ASCII; explicit 8bit is literal identity
subject to the declared charset. Base64 uses the canonical standard padded
alphabet and rejects stray whitespace, noncanonical or malformed input. It
accepts an unwrapped value with no physical newline, or uniform LF/CRLF
wrapping with 76 encoded characters per nonfinal line, up to 76 on the final
line, and one optional final terminator. Decoded UTF-8/ASCII is validated,
without replacing bytes or changing line endings; controls other than CR,
LF and tab are rejected. The source is capped at 1 MiB, header scan shares
the existing 32 KiB/256-line/128-field caps, and the returned body is capped
at 256 KiB.

No header values or body text are included in diagnostics. Body contents
may be sensitive; only the explicit successful output returns them. There
is no file access, mailbox login, syncing, URL/image retrieval, link
interpretation, external request or send action. The existing metadata-only
mail operations continue to stop at the header separator.

The [passive-mail checker source](../examples/passive-mail-summary/check.py)
describes interoperable output from an independent standard-library mail
writer and a summary of declared type, line count and a marker flag. Its
companion formulas and expected output are not in this snapshot, so the
standalone example cannot be run from it. See the
[plain-body atom tests](../std/mail_plain_body_test.go) for direct checks.
