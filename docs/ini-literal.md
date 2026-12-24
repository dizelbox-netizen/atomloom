# Literal INI interchange

These pure atoms accept or emit an explicit local INI subset. They do not
read files, apply configuration, recognize includes, interpolate values, or
infer value types. Do not pass secret-bearing configuration to examples.

- `ini.decode_literal@1.0.0 {text:string} -> records` emits ordered exact
  `{section:string,key:string,value:string}` records. Bare section headers
  start in column one as `[Name]`; a setting starts in column one and uses
  the first `=` as separator. Horizontal ASCII spaces and tabs at line end
  and around `=` are layout, not part of the logical value. Blank lines and
  whole-line `#` or `;` comments are discarded. The value's interior
  spaces/tabs and separators, case, spelling, leading zeros and explicit
  empty string are preserved. No quote/escape syntax or inline comments.
- `ini.encode_literal@1.0.0 {entries:records} -> string` emits exactly
  those three fields, ordered by input section runs and row order; a section
  cannot reopen. Output uses one LF per logical line, no comments, and no
  surrounding spaces. A record value with outer whitespace is rejected
  rather than being silently trimmed. Empty input produces empty output.

Identifiers are case-sensitive ASCII letters or underscore initially, then
ASCII letters, digits, underscores, hyphens, or dots, at most 64 bytes.
Case-insensitive `DEFAULT` is reserved as a section name and rejected.
Duplicate sections or keys within a section, settings outside sections,
nonempty snapshots containing an empty section, incorrect row shapes,
and unsupported layouts such as continuation lines are rejected as a
whole. Different key cases are distinct. Encoders and decoders reject
Unicode whitespace at the edges of logical values rather than guessing
layout. Values preserve Unicode without normalization and allow interior
tabs, but no other control scalars, embedded newlines, Unicode line/paragraph
separators, or BOM characters.

Limits: 128 KiB source and output, 4,352-byte physical lines, 4 KiB
per logical value, 64 sections, 1,024 total entries. LF and CRLF inputs may
both be read; bare CR is not a newline. The subset is not arbitrary INI
compatibility. The [independent Python test](../examples/ini-literal-interchange/check.py)
uses the standard library with interpolation disabled and case preservation.

The [two-snapshot summary formula](../examples/ini-snapshot-summary/flow.loom)
juxtaposes exact `(section, key)` identities and returns only counts of added,
removed, changed and unchanged settings. It never applies either snapshot.
