# Passive saved-mail multipart inventory

`mail.multipart_inventory@1.0.0 {message:string} -> records` reads only
caller-supplied UTF-8 text; it is not a decoder for arbitrary binary EML
files. It accepts a narrow explicit top-level `multipart/mixed` profile
with one ASCII boundary (1–70 bytes) and non-nested declared leaf parts.
The resulting records follow source order and have exactly
`{media_type:string,disposition:"inline"|"attachment"|null,raw_body_bytes:int64}`.
Declared media and disposition tokens are lowercased. Null means the
disposition header was absent. Media parameters, header values, addresses,
subjects, filenames and bodies are never returned.

`raw_body_bytes` counts the actual transfer-representation bytes read by
Go's raw multipart reader after the part's header separator, not decoded
attachment bytes and not a canonical reserialization. The framing
newline immediately preceding a delimiter is excluded; retained body
line endings count exactly as supplied. Base64 and quoted-printable text
are **not** decoded or validated. This is not MIME conformance checking,
message authentication, or a claim about the true content type.

Limits: 1 MiB UTF-8 source, 1–32 parts, 256 KiB raw body per part;
each top/part header has the existing bounded scan (32 KiB prefix, 256
physical header lines, 998 bytes per line, 128 fields, 4 KiB unfolded
values). One structural LF or CRLF style is required across the header
separators and boundaries. The final boundary requires a line ending.
The narrow profile rejects preambles, epilogues, padded/ambiguous
delimiters, duplicate relevant headers, absent required Content-Type,
unknown transfer labels, nested multiparts and message parts. An
invalid/truncated part rejects the whole inventory and diagnostics
contain no source data.

The atom does not read disks, contact an inbox, render hyperlinks or
HTML, extract attachments, or execute any contents. The [offline
example](../examples/mail-multipart-inventory/) generates a disposable
synthetic message with Python's standard library and checks wire counts
against the actual native CLI.
