# Saved web metadata audits

The six pure operations take caller-supplied saved data. None fetches, opens a
browser, handles credentials, or implies that a capture is genuine or complete.

| Operation | Inputs | Closed result |
| --- | --- | --- |
| `http.audit_saved_content_length` | `values:array` (one captured field), `body_bytes:int64` (nonnegative caller count) | `matches`, `observed_short`, `observed_long` |
| `http.audit_saved_age_budget` | `values:array` (one captured Age), `elapsed_seconds:int64`, `budget_seconds:int64` (both nonnegative) | `within_budget` (strictly below), `at_budget`, `over_budget`, `remaining_seconds` (clamped to zero) |
| `http.audit_saved_media_type` | `before:array`, `after:array` (each one captured Content-Type) | `same_media_type`, `before_has_charset`, `after_has_charset`, `same_declared_charset` |
| `http.inventory_allow_methods` | `values:array` (one or more saved Allow fields) | `standard` fixed nine method flags, `extension_count` distinct unknown tokens |
| `html.audit_document_ids` | `html:string` | `id_count` occurrences, `distinct_id_count`, `duplicate_id_count` distinct values occurring more than once |
| `html.audit_id_references` | `html:string` | `references`, `unique`, `missing`, `ambiguous` occurrence counts |

Content-Length and Age admit one unsigned ASCII decimal within signed int64
(one bounded field of at most 128 bytes including outer SP/HTAB, leading zeroes
allowed). Repeated fields, comma lists, signs, and overflow refuse. Compare the
length only when the caller knows its byte count represents the same wire
representation and that its method/status/framing makes the comparison useful.
Age compares declared Age plus explicitly supplied elapsed seconds against an
explicit budget (e.g. a reviewed max-age). It does not derive elapsed time,
freshness, policy, or revalidation behavior.

Media comparison uses the existing strict captured Content-Type parser, compares
media type and token-valued charset labels ASCII-case-insensitively, and reports
charset equality only when both are declared. It does not compare other
parameters, recognize charset aliases, or sniff payload bytes. Allow uses
case-sensitive HTTP tokens, at most 16 lines, 4 KiB aggregate raw text, 64
distinct methods, and 64 bytes per token. Repeats deduplicate; a sole empty
field advertises zero methods. A declaration does not grant authority or
guarantee availability.

DOM audits use the existing tolerant saved HTML parser, not a live browser or
validation model. They count literal nonempty IDs and tokenize authored
`aria-labelledby`, `aria-describedby`, and `aria-controls` by HTML whitespace.
Reference occurrences (including repeats) count independently; value matching
is case-sensitive, with no deduplication or normalization. Only HTML-namespace
elements are counted; HTML template elements and their contents are excluded.
First parsed attributes are used. Bounds: 256 KiB source, 8192 traversed nodes,
512 bytes per ID/reference and 4096 per reference attribute / 4096 occurrences.
Neither hidden state nor accessibility behavior is evaluated. IDs, attribute
values, header values, and payload bytes are never returned. Malformed inputs,
caps, and cancellation refuse the entire receipt.
