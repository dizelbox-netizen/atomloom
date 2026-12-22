# Read a bounded local vCard 4.0 subset

`contact.decode_vcard@1.0.0` takes `{text:string}` and returns local records
in input card order. This profile is inspired by vCard 4.0 (RFC 6350), not
general format conformance, account import or an address-book integration.

Each card begins `BEGIN:VCARD`, immediately followed by `VERSION:4.0`, and
ends with `END:VCARD`. Each requires a singleton `FN` and a singleton
`UID`: either `UID;VALUE=text` with nonblank text and no controls, or bare
`UID:urn:uuid:` followed by the canonical lowercase 8-4-4-4-12 hexadecimal
form (not a claim about the UUID's origin, variant or version). Exact decoded
UIDs must be unique across cards. Optional `N` has five literal, possibly
empty components separated by unescaped semicolons.

The result is `{uid,formatted_name,name,emails,phones}`. The optional
structured `name` is `{family,given,additional,prefix,suffix}` or null;
it does not replace `FN`. EMAIL and TEL each keep relative source order.
Email entries carry `{value,types}`; phone entries carry
`{value,types,kind}`. An optional TYPE parameter is a comma-delimited ordered
list of distinct lowercase tags: `home` and `work` on either kind,
plus `cell`, `voice` and `fax` on TEL. Parameter order may vary; repeated
parameters, repeated tags and unknown tags fail. An email value is exact text
with one `@`, nonempty sides, and no spaces or controls; this is not email
validation or verification. TEL defaults to literal text, or accepts explicit
`VALUE=text` or `VALUE=uri`. URI form must have an exact `tel:` prefix, a
digit, and only digits, leading plus or dash, dot and parenthesis separators;
no parameters, arbitrary URI, lookup or dialing. Its result kind is
`tel_uri`; literal text kind is `text`. There is no number, address, case,
space or name normalization.

UTF-8 LF or CRLF input accepts folded continuation lines (remove the first
SPACE or TAB; code points cannot split across physical lines). A terminal
newline is optional; blank lines and bare CR fail. Text escaping supports
backslash, comma, semicolon and newline. Unsupported fields (including
PHOTO, URL and notes), v3, grouped properties, unknown parameters and
malformed cards reject the entire input. The empty string is an empty
snapshot.

Limits: 256 KiB source, 8 KiB unfolded line, 512 cards, 32 entries of each
detail kind per card, 256-byte UID and 1 MiB encoded output. Real contact
values can identify people; keep any input/output private. The decoder
does not access, modify or send an address book, dial, or fetch any URI,
and errors do not echo contact values.

## Write the exact local profile

`contact.encode_vcard@1.0.0` takes `{contacts:records}`: exactly the five
fields returned by this decoder, with exact structured name and detail
shapes. It outputs records in caller order, fields as UID, FN, optional N,
EMAIL entries, then TEL entries, preserving order within each detail list
and TYPE list. An exact canonical lowercase UUID URN uses bare UID;
other permitted UIDs use `UID;VALUE=text`. TEL writes an explicit VALUE
parameter matching `text` or `tel_uri`. An empty snapshot emits an empty
string.

The writer emits CRLF and folds physical lines at at most 75 octets without
splitting a UTF-8 codepoint. It preserves decoded text, tag order, case,
numbers, address spelling and the difference between a null name and an
explicit empty structured name. It does not preserve original source bytes,
line folding or interleaving of EMAIL and TEL properties. It validates all
inputs against the same strict contact profile; unknown fields, unsupported
parameters, duplicate UIDs, and unsupported values fail without a partial
result. The same unfolded-line and source limits apply to written bytes, and
the reader's 1 MiB output limit is checked so a successful output round-trips.
The output is a local string; nothing is synced, uploaded, imported or sent.
