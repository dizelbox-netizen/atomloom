# URL components and nested JSON paths

These are pure data operations. They don't resolve a DNS name, open a
URL, follow a redirect, read a file or authorize a destination. URL output
is still untrusted data; a host that fetches a URL must apply its own
destination policy.

## URLs and form query strings

- `url.parse_http@1.0.0` takes an absolute HTTP(S) `url` without userinfo
  and returns `scheme`, `host`, `port`, `path`, `query` and `fragment` as
  strings. Host excludes any port and IPv6 brackets; port is empty unless
  provided. Path and fragment remain escaped; query is the raw substring
  after `?`.
- `url.resolve_http@1.0.0` resolves `reference` against an absolute
  HTTP(S) `base`, returning a validated URL string. A reference may change
  the host; this isn't a permission check.
- `url.query_pairs@1.0.0` decodes a query string without the leading `?`
  to ordered `{key,value}` records. A leading `?` is not stripped and would
  be treated as key data. It preserves duplicate keys and blank
  values. A bare key decodes to an empty value.
- `url.encode_query_pairs@1.0.0` encodes those records back into a form
  query string. It keeps record order, uses `+` for spaces, escapes
  delimiters and emits `key=` for an empty value.

## References into JSON objects

A pointer starts with `/`, except the empty pointer denoting the whole
object. Within segment names, use `~0` for a tilde and `~1` for a slash.
Array positions are decimal, zero-based, without sign or leading zeroes
(other than `0` itself). There is no wildcard, URL decoding, append
marker or expression evaluation.

- `json.pointer_get@1.0.0` takes `document: object` and `pointer: string`.
  It returns `{found,kind,value}`. Missing is different from a present
  `null`; both carry a null `value`, but only the latter has `found:true`.
- `json.pointer_replace@1.0.0` takes those ports and a `replacement`
  object with exactly one `value` field. It replaces an existing value
  in a copy. Replacing the whole document requires an object value.
- `json.pointer_remove@1.0.0` removes an existing object field or array
  element in a copy. Removing the root and mutating missing locations are
  errors.

- `json.leaf_paths@1.0.0` takes a typed JSON `document: object` and returns
  ordered `{pointer,kind,value}` records for each present terminal value.
  It recursively traverses nonempty objects (keys in byte-lexicographic
  order) and arrays (numeric index order), emitting scalar values and empty
  containers. An empty root object emits one row with pointer `""`,
  kind `"object"`, value `{}`. Explicit null, empty arrays and empty objects
  are distinct; missing paths produce no row. Signed int64 values retain
  their exact type and value; dots in keys are literal, and slash/tilde
  are escaped as above. It does not enumerate absent paths, match wildcard
  schemas, reconstruct source lexical spelling, or access files or URLs.
  Each output pointer can be passed to `json.pointer_get` on the original
  typed document. Limits: normalized compact input 512 KiB, 16,384 total
  visited nodes, 4,096 terminal rows, 32 path segments, 2,048 UTF-8 bytes
  per escaped pointer, 512 KiB per `pointer_get` result envelope, and
  1 MiB compact output. Any violation rejects the
  whole operation; there is no partial inventory. The core JSON input
  normalization applies before the atom, including its treatment of
  isolated surrogate escapes. See [the editable report inventory](../examples/json-leaf-inventory).

```sh
go run ./examples url-data json-paths
```

The examples use reserved fictional URLs and preserve exact integers and
escaped field names. They perform no external access.

## Write typed JSON Lines

`jsonl.encode@1.0.0` takes `rows: records` and returns deterministic compact
text: one JSON object per line in input order, with sorted keys and an LF
after each record. Empty input yields an empty string. Unicode text, nested
explicit nulls, booleans and exact signed int64 values round-trip through
`jsonl.decode`. An embedded newline is escaped inside its JSON string, so
it does not create an extra record. Non-object rows are not supported.
Limits include 50,000 records, 256 top-level fields per record, 65,536 bytes
per encoded line before LF and the core output-size limit. There is no
file or network I/O.

```sh
go run ./examples json-lines-roundtrip
```

## Read a JSON array or record batch strictly

`json.decode_array@1.0.0` decodes text with an array root into typed
values. `json.decode_records@1.0.0` additionally requires every element
to be an object so the output can flow into record operations directly.
An empty array is valid for both. The decoder rejects duplicate object
keys, fractional numbers and values outside int64 rather than coercing.

`json.inspect_document@1.0.0` reports the root kind and counts objects,
arrays and scalar values, plus maximum depth with the root at depth 1.
Key names and scalar payloads do not appear in the report. These pure
operations share input-byte, depth and value-count limits; parsed arrays
also have a canonical output-size limit.

```sh
go run ./examples typed-json-intake
```

## Read a saved JSON text sequence

`jsonseq.decode@1.0.0` takes UTF-8 `text: string` and returns an ordered,
heterogeneous `array`. A frame starts with ASCII RS (0x1E), contains one JSON
value (possibly multiline), and ends with LF (0x0A). CR before LF is allowed
JSON whitespace, and an escaped `\u001e` inside a value is data, not a
separator. The empty string yields an empty array. A nonempty prefix, BOM,
empty frame, second JSON value in a frame, or missing final LF rejects the
entire sequence; nothing is skipped or returned on error. The required LF
provides trailing whitespace for top-level numbers, booleans and null;
framing cannot detect complete missing frames, and there is no end marker.

This local profile follows the encoder framing in [RFC 7464 §2.2 and
§2.4](https://www.rfc-editor.org/rfc/rfc7464.html#section-2.2) rather than
its optional recovery behavior. The core JSON decoder rejects duplicate names
and accepts exact signed int64 numbers only (no fraction or exponent).
As elsewhere in the core, an escaped isolated UTF-16 surrogate becomes
U+FFFD; this operation does not preserve raw JSON lexical spellings.

Limits are 256 KiB input, 64 KiB JSON body per frame excluding the leading RS
and last LF, 1,024 frames, depth 47 per value (root depth 1), 32,768 aggregate
value nodes and 512 KiB compact Go JSON output (including JSON escaping).
The depth limit leaves room for the sequence array and the formula's output
object. Additional nesting downstream can still hit the engine's depth limit.
The atom does not read files, open streams or produce output incrementally.
Try [the saved telemetry capture](../examples/saved-json-sequence).

## Write a replayable JSON text sequence

`jsonseq.encode@1.0.0` takes a heterogeneous `values: array` and returns
an RFC 7464 sequence as a string. It writes compact JSON in array order,
with RS before each value and LF after it. An empty array returns an empty
string; null, false, repeated values, and exact signed int64 numbers retain
their meaning. Go's standard JSON encoder sorts object keys and escapes
control characters in strings, including RS and LF. This is deterministic
output, not a canonicalization standard or reconstruction of source spelling.

The encoder checks the same frame, transcript, depth and value-count
limits as the decoder. Frame and transcript byte caps include JSON escaping;
RS and trailing LF count toward the transcript cap only. The compact replay
array also fits the decoder's output limit. Over-limit input returns no
partial transcript. The atom does not send data, open a stream or write
files. Try [the editable replay example](../examples/saved-json-sequence-roundtrip).

## Make an offline PNG thumbnail from a JPEG

`image.jpeg_thumbnail_png@1.0.0` takes canonical Base64 JPEG `data`,
`box_width` and `box_height` (1–240 pixels each). It accepts an
eight-bit baseline sequential JPEG with one complete grayscale or
three-component scan, not progressive, four-component, multi-scan
or appended/concatenated images. It checks input framing and bounds
before fully decoding pixels: 256 KiB source, stored sides up to
2,048 and up to 1,048,576 stored pixels. Invalid EXIF orientation
metadata, unsupported frames and truncated inputs fail closed.

The atom applies all eight supported EXIF orientations, including
mirrored cases. A missing orientation is represented as null and
treated as upright. The thumbnail fits the display-oriented image
inside the requested box without upscaling, sampling the nearest
pixel at each destination pixel center. The result is a freshly
encoded opaque PNG (at most 128 KiB) from the standard decoder's RGB
pixels. It copies no JPEG metadata and does not apply ICC colour
profiles. Returned `stored_width` and `stored_height` describe the
JPEG; `width` and `height` describe the PNG.

The result includes `exif_orientation`, canonical Base64 `png`,
`source_sha256` of all supplied JPEG bytes, and `png_sha256` of the
exact PNG bytes. These hashes identify bytes, not a listing or the
photo's provenance. A newly encoded PNG's compressed bytes can differ
between Go standard-library encoder versions even when its dimensions
and every decoded pixel are identical. `image.resize_png_contain` and
`image.diff_mask_png_rgba8` likewise produce PNGs through the current
standard-library encoder, not a cross-toolchain canonical PNG byte stream.
Verify a PNG byte pin against the exact returned bytes; for a portable
pixel fixture, compare the decoded dimensions and every pixel instead.
Failure returns no thumbnail or partial result.
The atom opens no URL or file, writes no assets, and does not
change the saved-card Studio photo workflow.
[Try the local thumbnail fixture](../examples/saved-jpeg-thumbnail).

## Draw observed integer points as static SVG

`chart.svg_points_int@1.0.0` takes 1–64 records, distinct `time` and
`value` column names, a `title`, plain-text `time_label` and `value_label`,
and integer `width` and `height` from 560×220 to 1600×1200. The two
selected columns hold exact signed int64s; other columns are ignored.
Times must be strictly increasing in input order. The atom rejects ties or
regressions instead of silently sorting or dropping observations. Single
observations and constant-value axes are centered.

Time and values are scaled relative to their observed minima and maxima
using integer floor; exact decimals remain in the axis extrema, per-point
titles and ordered accessibility description. Same-pixel points remain
separate marks in the SVG. Points are never connected and missing values
are not inferred. Titles and axis labels are escaped text; the SVG has
no scripts, links, resources or animation. The atom returns SVG text,
not a file or server. See the [saved price observation example](../examples/static-observed-price-points).

## Read a saved HTTP Retry-After field

`http.decode_retry_after@1.0.0` takes `values: array` with exactly one captured
string (no header name or line ending) and a caller-supplied
`reference_unix: int64`, in whole UTC Unix seconds. Do not join repeated
fields before capture. It returns `{kind, delay_seconds, target_unix}`.
For `delay_seconds`, the delay is the non-negative decimal exactly as
an int64 (leading zeros are allowed) and the target is null. For
`imf_fixdate`, the target is the captured absolute date as a Unix integer
and the delay is the positive difference from the reference, or zero if
the target has passed or equals the reference. A difference above MaxInt64
is rejected; neither input consults the machine clock.

This is a local subset of [RFC 9110 §10.2.3](https://www.rfc-editor.org/rfc/rfc9110.html#section-10.2.3)
and [§5.6.7](https://www.rfc-editor.org/rfc/rfc9110.html#section-5.6.7), not a
conforming general HTTP recipient: the RFC requires recipients to accept
obsolete date forms too. This atom trims only outer ASCII SP/HTAB, with
a 128-byte cap before trim. It accepts a strict subset of IMF-fixdate:
the weekday must match, case and literal GMT are exact, Gregorian
years are limited to 1900–9999, and leap seconds are rejected. Obsolete
date forms, absent or repeated values, signs, quoting and combined
fields are rejected. This does not send, schedule, or retry
requests. See the [saved Retry-After example](../examples/saved-retry-after).

## Read a saved HTTP Content-Range field

`http.decode_content_range@1.0.0` accepts `values: array` with exactly
one captured string, without the header name or line ending. It supports
only the bytes unit (ASCII case-insensitive), based on
[RFC 9110 §14.1 and §14.4](https://www.rfc-editor.org/rfc/rfc9110.html#section-14.4).
It trims outer ASCII SP/HTAB, with a 128-byte cap before trim, and requires
one ASCII space between the unit and the range with no other internal
whitespace. ASCII decimal components may have leading zeros but must
fit non-negative int64.

The output has five fields: `kind`, `start`, `end_inclusive`,
`complete_length`, and `declared_span_length`. A `partial` range has
ordered inclusive endpoints and a span of end minus start plus one,
also bounded to int64. A numeric complete length must exceed the end;
an asterisk means unknown and returns null. An `unsatisfied` range
must declare a numeric complete length, which can be zero; its
endpoints and span are null. Absent, repeated, combined, unsupported,
and malformed fields are rejected without partial results.

This decodes a header declaration only. It does not check the HTTP
status, inspect or count actual body bytes, verify archive coverage,
or fetch, reconstruct or reassemble anything. See the
[saved Content-Range example](../examples/saved-content-range).

## Read a saved HTTP Content-Type field

`http.decode_content_type@1.0.0` accepts `values: array` containing
exactly one captured field value, without a header name or line ending.
It returns an object `{media_type, parameters}`, where the concrete
type/subtype and parameter names are lowercase ASCII and parameter
values are exact case-preserved token or decoded quoted strings.
Parameters are keyed by name; order and original quoting are not retained.
An absent parameter remains absent, while an empty quoted value is
the empty string. Unknown token names, including literal starred names,
are preserved without interpreting extensions or RFC 2231 continuations.

This is a bounded ASCII subset of the HTTP media type syntax, not a
general recipient, MIME parser, registry validation, or content negotiation
implementation. It accepts HTTP token characters in a concrete media type
with an unspaced slash, no asterisks in type/subtype, and semicolon-separated
parameters with an unspaced equals sign. Only outer and separator SP/HTAB
are accepted; quoted content allows ASCII SP and visible characters
with quoted-pair decoding, not internal HTAB, non-ASCII or controls.
Quoted commas/semicolons are data. Empty parameter segments or unquoted
empty values, trailing separators,
unquoted commas, duplicate parameter names even with identical values,
multiple field values, wildcard ranges, and malformed values fail closed.
Limits: 2,048 bytes including outer whitespace and 32 parameters. No partial
output on error or cancellation.

For an explicitly selected JSON-body policy, compose `http.decode_content_type`
with object/string comparisons and a guarded `json.decode`. The
[saved Content-Type JSON example](../examples/saved-content-type-json)
requires an explicit UTF-8 charset as a caller policy; JSON in general is
not required to declare this parameter. The atom only parses a declaration:
it does not inspect bytes, sniff, transcode, authorize a recipient, or
confirm that the declared charset or type matches the actual response.

## Digest saved raw binary bytes without converting to text

`digest.sha256_base64@1.0.0(data: string)` takes canonical padded standard
Base64 of already supplied raw bytes, including arbitrary non-UTF-8 octets.
It returns an object with `bytes` (decoded length as int64), `sha256`
(lowercase hexadecimal of SHA-256 over the raw bytes), and
`sha256_base64` (canonical padded Base64 of the same 32-byte digest).
The empty string represents the empty byte sequence and is valid.
The digest is not over the encoded Base64 text.

Decoded input is capped at 256 KiB (262,144 bytes). Encoded size and
padding-adjusted decoded size are checked before allocation; exact canonical
re-encoding is checked after strict decoding. Whitespace, URL-safe alphabet,
invalid or noncanonical padding, malformed data, oversized input and
cancellation return no partial output. The atom does not return the
underlying bytes or interpret their media type.

The [saved binary response example](../examples/saved-binary-response-check)
uses ordinary operators to construct an exact canonical single
`sha-256=:BASE64_DIGEST:` string from that digest and compare it with a
caller-supplied expected Content-Digest field and nonnegative byte count.
The two mismatch flags remain independent. This is an exact caller policy,
not a general structured-field parser or a claim that the supplied bytes
are genuine HTTP content. No request is sent, no file opened, and no
authentication, signature, provenance or safe processing is established
by a matching hash.

## Read saved iCalendar busy periods

`calendar.decode_ics_freebusy@1.0.0` reads supplied text and returns only
ordered `{start,end,kind}` records. Boundaries are UTC Unix seconds and
reported as half-open intervals. Both repeated properties and comma lists
retain order and multiplicity, without merging. Kinds are `busy` (default
or explicit), `busy_tentative`, or `busy_unavailable`.

This is a strict local subset of [RFC 5545 §3.6.4](https://www.rfc-editor.org/rfc/rfc5545.html#section-3.6.4)
and [§3.8.2.6](https://www.rfc-editor.org/rfc/rfc5545.html#section-3.8.2.6):
one VCALENDAR with VERSION 2.0 and PRODID, optional Gregorian scale,
and one VFREEBUSY with UID and UTC DTSTAMP. UID, PRODID and DTSTAMP are
validated but not returned. If supplied, UTC DTSTART and DTEND must
both be present, ordered, and contain the busy periods without clipping.
Names and supported FBTYPE tokens are uppercase. Only explicit UTC
start/end periods are supported, not durations, local timestamps,
offsets, leap seconds, FREE or unknown FBTYPE. This reject-by-default
profile does not implement the RFC's extension fallback. Attendees,
organizers, contacts, URLs, other properties and other components
are refused, not silently retained. Text and folding follow the
local ICS scanner (up to 64 KiB input, 8 KiB unfolded line, 128 periods).

No busy periods means no supplied busy declarations, not verified
availability. The atom does not read calendars, fetch URLs, book time
or evaluate invitations. See the
[saved freebusy example](../examples/saved-freebusy).

## Read selected cells from saved ODS

`worksheet.decode_ods_cells@1.0.0` takes supplied `content.xml`
as `text`, an exact sheet name, and integer `row_limit` (1–256) and
`column_limit` (1–128). These bound a top-left rectangle, not a
completeness check. For saved ODS bytes, pass its content member
through `archive.zip_read_text` first. The atom never opens files,
archives or external resources itself.

This strict profile uses the repeat rules from
[OASIS ODF 1.3 Part 3](https://docs.oasis-open.org/office/OpenDocument/v1.3/os/part3-schema/OpenDocument-v1.3-os-part3-schema.html#attribute-table_number-columns-repeated).
It accepts both 1.3 and 1.4 [ODF wrappers](https://docs.oasis-open.org/office/OpenDocument/part3-schema/OpenDocument-v1.4-os-part3-schema.html)
with the same local data subset, not full format conformance.
Repetitions preserve position and only selected typed cells
materialize. The records have `row`, `column`, `address`, `kind`
and `value` in row-major order. Plain strings retain leading zeros.
Booleans come only from explicit Boolean attributes, not numbers
or displayed labels. The integral numeric profile admits canonical
decimal integers within ±9,007,199,254,740,991. Store larger exact
identifiers as text. Untyped blanks produce no record; an explicit
typed empty string remains a string. Styles and display are not
interpreted.

Within the selected rectangle, formulas (including cached results),
merged and covered cells, rich text, embedded links and other types
are rejected. Values outside the rectangle and on other sheets are
not interpreted. Ambiguous sheet names, invalid namespaces and
XML directives fail closed. The XML cap is 256 KiB, output is limited
to 4,096 cells and 512 KiB, and logical dimensions are bounded to
1,048,576 rows and 16,384 columns. See the real
[Calc-saved ODS example](../examples/saved-ods-cells).

## Decode exact subsecond UTC instants

`time.decode_rfc3339_instant@1.0.0` takes `text: string` and emits
`{seconds,nanoseconds,utc}`. The signed int64 Unix seconds are floored;
the fractional field is an integer in 0–999,999,999. One nanosecond
before 1970-01-01 UTC is (-1, 999999999). The canonical UTC string
uses uppercase Z and omits trailing fractional zeros. Sort by both
integers to order observations within a second. The atom does not use
a floating number or a single epoch-nanoseconds scalar.

This is a strict local profile of [RFC 3339 §4.3 and §5.6](https://www.rfc-editor.org/rfc/rfc3339.html#section-5.6):
uppercase T and Z, valid proleptic Gregorian dates, optional decimal
fraction with one to nine digits, explicit Z or numeric offset from
00:00 through 23:59 either way, and years 0001–9999 both before and
after UTC conversion. Unknown -00:00 offset, lowercase separators,
whitespace, leap seconds and excessive fraction digits are rejected,
not normalized. The cap is 35 bytes before parsing. It reads no
clock, zone database, file or network data. See the
[saved SQLite telemetry example](../examples/saved-nanosecond-telemetry).

## Audit quiet frames in saved PCM16 WAV

`audio.wav_pcm16_quiet_runs@1.0.0` accepts the same bounded canonical
mono or stereo PCM16 WAV in padded Base64 as the existing WAV
inspect and clip atoms (8–192 kHz, up to 1 MiB, no auxiliary chunks).
It takes integer `threshold_abs` (0–32768) and `min_frames` (1 up
to the shared profile's mono frame limit). A frame is quiet only
when the absolute sample value in **every** channel is at most
the threshold. In particular -32768 has magnitude 32768.

The output has one record per maximal contiguous quiet run whose
length reaches the minimum: `{start_frame,end_frame,peak_abs}`.
Bounds are zero-based, start-inclusive and end-exclusive. The
peak is measured across every frame and channel in the run. No
qualifying frames means an empty list. More than 4096 qualifying
runs rejects the entire output rather than dropping late runs.

This measures stored digital samples, not speech or acoustic
silence, and does not play, filter or resample them. See the
[FFmpeg-written sample](../examples/saved-pcm16-quiet-runs).

## Read saved Git line counts

`git.decode_numstat_z@1.0.0` takes canonical padded Base64 bytes
(`data: string`) in the
[Git diff --numstat -z format](https://git-scm.com/docs/diff-format.html#_other_diff_formats).
It is not a Git command: it reads no repository or file, follows
no path and runs no diff, check-out or external program.

The ordered records contain `path`, `original_path`, `binary`,
`added_lines` and `deleted_lines`. A single path is NUL terminated;
a paired-path frame has a NUL sentinel followed by the old and new
NUL-terminated paths. The output path is the new path for a pair.
The decoder does not distinguish copy from move. Only the two count
separators are TAB syntax; TAB, CR or LF in a path remain unchanged.
Line counts are nonnegative canonical decimal int64, with no leading
zero except zero itself. Two hyphens indicate binary data and yield
two null counts, not zeros. Mixed or malformed counts are refused.

The inert path rules match the [saved Git status profile](git-status-v1-z.md).
Limits: 256 KiB decoded transcript, 2,048 records, 4,096 bytes per
path and 512 KiB encoded results. Empty bytes give no records.
Malformed framing or a limit breach refuses the whole transcript.
These counts do not certify repository contents or review status.
See the [genuine synthetic Git example](../examples/saved-git-numstat).

## Read a saved HTTP Link field

`http.decode_link_header@1.0.0` takes the captured `value: string` of
one HTTP `Link` field, without the field name or a line ending. It
returns rows `{href, relations, title, media_type}` in original order.
`href` is unchanged and unresolved. The atom has no base URL, does
not establish an origin match, and never follows, resolves DNS for,
or approves a destination. It does not combine multiple named headers.

This fail-closed local profile is based on [RFC 8288 §3](https://www.rfc-editor.org/rfc/rfc8288.html#section-3).
It distinguishes commas in angle-bracketed URI references and quoted
parameters from list separators. Fields use printable ASCII plus SP/HTAB;
quotes and quoted pairs are decoded, but there is no folded line or
non-ASCII title support. Empty/whitespace-only fields yield an empty
array; leading, consecutive or trailing commas do not. Absolute targets
must be credential-free HTTP(S); nonempty path, query or fragment
references also work. Scheme-relative targets, raw non-URI characters,
malformed percent escapes, and decoded controls, backslashes or
bidirectional controls are rejected. Case and percent-escape spelling
of the target are preserved, as are repeated link rows.

Each link requires one `rel` plus optional single `title` and `type`
attributes. Absent title or type becomes an empty string. Present titles
must be nonempty; a type must be a plain type/subtype without parameters.
Parameter names and relation names are case-insensitive. The
[IANA-registered](https://www.iana.org/assignments/link-relations/)
subset is `alternate`, `canonical`, `collection`, `first`, `last`,
`next`, `prev`, `previous`, `self`, `up`. Relation names are returned
lowercase, in order, with no implicit alias merging. A quoted relation
list uses internal spaces, not tabs. Duplicate parameters/relation
tokens, `anchor`, `rev`, and every unsupported attribute are refused,
not ignored. This is not a full RFC parser.

Limits are 32 KiB input, 128 links, 2,048 target bytes, eight relation
tokens per link, 512 decoded title bytes, 255 media-type bytes, and
64 KiB compact JSON output. Failure returns no partial rows.
[Open the saved pagination example](../examples/saved-http-link-header).

## Inventory a saved Sitemap

`sitemap.decode@1.0.0` takes UTF-8 XML `text` and an exact HTTP(S) `origin`.
It returns `{kind, entries}`: `urlset` for page URLs or `sitemapindex`
for sitemap references. Both preserve entry order and the decoded text
of `{loc, lastmod}`; an empty `lastmod` means it was absent. The origin
is scheme plus authority only, and link origins must use the exact same
host spelling and explicit port, if supplied. No URL is opened, rewritten,
resolved, or tested. The parser does not establish permission, site
ownership, path scope, reachability, freshness, or crawl order.

The [Sitemap protocol](https://www.sitemaps.org/protocol.html) informs this
narrow offline profile, not a full XSD validator. It accepts the core
Sitemap namespace, including valid prefix aliases, optional UTF-8 BOM,
XML 1.0 UTF-8 declaration, ordinary comments, CDATA as character data,
and an optional root-only `xsi:schemaLocation` when it names the
matching official HTTP(S) schema. The hint is not fetched. Foreign tags
or attributes, DTDs, other processing instructions, and nonstandard
entities are rejected. Entries begin with one `loc`; they may carry a
single `lastmod`. URL entries may then include `changefreq` (one of the
seven protocol values) and `priority` (0–1, up to six decimal places).
These two advisory fields are validated and omitted. Index entries
do not admit either field.

A `loc` is an ASCII HTTP(S) URI (non-ASCII content must be percent-encoded),
at most 2,047 bytes after XML decoding. Relative references, fragments,
credentials, decoded controls, backslashes, bidirectional controls,
and repeated exact locations are invalid. `lastmod` accepts a complete
calendar date or a date with time to minutes, optional seconds and
1–9 optional fractional-second digits. Time requires `Z` or a known
`±HH:MM` offset; year zero, leap seconds and `-00:00` are invalid. The
spelling is retained; no dates are converted or treated as verified claims.

Other limits are 256 KiB XML, 1–1,024 entries and 256 KiB compact JSON
output. Invalid or over-limit documents return no partial inventory.
[Try both document forms](../examples/saved-sitemap-inventory).

## Review a three-way JSON reconciliation

`json.merge_three_way@1.0.0` takes `base`, `left` and `right` objects.
Independent edits combine; identical edits apply once. Arrays and
replacement of a non-object by an object (or vice versa) are treated as
whole values. Missing fields remain distinct from explicit nulls.

The result is either `{status:"merged",document:object}` or
`{status:"conflict",paths:array}`. Conflicts report sorted, unique,
shortest overlapping paths as arrays of literal key segments. For
example, a conflict on the key `a/b` is reported as `[["a/b"]]`. No
document or conflicting values are produced on conflict. The same
document depth, byte and edit limits as the guarded leaf operations apply;
this operation never writes or applies changes to a stored file.

See [the two-branch example](../examples/json-three-way-review/flow.loom.json).
