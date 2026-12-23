# Data quality

Run the offline audit with an exact-version pure formula:

```sh
atomloom run examples/data-quality/flow.loom.json --input examples/data-quality/input.json
```

Seven independent contracts (all at version `1.0.0`):

| Atom | Output and policy |
|---|---|
| `quality.column_profile` | Row count, missing/null/blank counts, JSON type counts and exact distinct non-null scalar count. Blank strings count as strings and scalars; arrays/objects aren't included in scalar cardinality. |
| `quality.required_fields` | Missing, explicit null and Unicode-whitespace-only strings are separate findings. Zero, false and present empty containers are not missing. |
| `quality.column_types` | Declared kinds are checked without coercion, including exact int64 and structural money/records types. Missing fields are left to `required_fields`. |
| `quality.unexpected_columns` | Lists properties outside an explicit allow-list, even when their values are null. |
| `quality.duplicate_keys` | Checks exact string/integer composite keys, distinguishes strings from integers, and reports the first matching row for each later duplicate. Invalid key cells are reported and their rows excluded from comparison. |
| `quality.referential_integrity` | Compares exact foreign keys against a separate reference table. Invalid parent keys reject the call; duplicate parents are a conflict. Unmatched or invalid child keys are returned as findings. |
| `quality.int_range_issues` | Checks one literal field against inclusive exact int64 bounds (`min`, `max`). Returns `missing`, `null`, `type_mismatch`, `below_min`, or `above_max` without copying input values. Inverted bounds reject the call. |

The [integer range scenario](../examples/integer-range-audit/flow.loom.json) audits synthetic temperatures without converting numeric strings or discarding problematic rows.

Findings identify the zero-based row, field and stable reason code, never the cell
value. Duplicate composite keys have an empty field and include the first row.
Input field names are literal, not paths. Keys are compared without trimming
nonblank values. Results are deterministic in input row order, then by field.
At most 10,000 rows per input table, 32 explicitly declared fields per list or
schema, and 4,096 issues per atom; exceeding a result limit fails rather than
silently truncating. Host byte, time and step limits still apply.


## Describe exact time-to-event observations with right censoring

`metrics.kaplan_meier_int@1.0.0` accepts up to 256 explicit
`observations` of shape `{id,tick,event}`. Use one distinct subject
ID (ASCII letters or digits, then ASCII letters, digits, underscore,
period or hyphen; at most 64 bytes), a nonnegative elapsed int64
duration from a common onset, and a Boolean. True means a recorded
event; false means observation ended without recording the event by
that time. An absent row is not treated as censored.

For each distinct duration in ascending order it returns
`{tick,at_risk,events,censored,survival_num,survival_den}`.
Tied events and censors both belong to the pre-tick risk set. The
Kaplan–Meier product multiplies by (at_risk − events) / at_risk
before removing all rows ending there. Censor-only rows leave the
estimate unchanged. Exact reduced fractions have base-10 string
components and a positive denominator. There is no floating point
rounding. Empty input returns no rows; duplicates or malformed
observations fail atomically. Serialized output is capped at 512 KiB.

The [Kaplan–Meier estimate](https://doi.org/10.1080/01621459.1958.10501452)
assumes right censoring that does not inform the event time under
the usual survival model. This atom does not check that assumption,
infer unreported events, account for delayed entry or competing
events, report uncertainty, or extrapolate. The
[SQLite equipment example](../examples/saved-equipment-survival)
provides actual synthetic typed CSV and an independent exact check.

## Text quality companions

All eight atoms below are pure and independently discoverable via
`atomloom atom <name>@1.0.0`.

| Atom | Contract |
|---|---|
| `text.rune_count` | Count Unicode code points, not bytes or grapheme clusters. |
| `text.rune_slice` | Extract a strict zero-based half-open code-point interval; reject out-of-range offsets. |
| `text.normalize_newlines` | Normalize CRLF, CR, NEL, LS and PS to LF. |
| `text.collapse_space` | Trim edges and collapse Unicode whitespace to a single ASCII space. |
| `text.line_metrics` | Count lines and nonblank lines and measure the longest line in code points; terminal LF does not add an empty line. |
| `text.strip_controls` | Remove C0/C1 control characters except tab, LF and CR. |
| `text.strip_bidi_controls` | Drop Unicode Bidi_Control characters only; preserve unrelated format characters such as ZWJ. |
| `text.strip_common_indent` | Normalize line breaks and remove the longest identical leading ASCII space/tab prefix shared by nonblank lines; do not expand tabs. |

## Typed CSV with an explicit schema

`csv.inspect@1.0.0` checks the whole CSV and returns `{columns,rows}`.
`csv.require_header@1.0.0` checks the same CSV against an exact ordered
`columns` array and returns the original string unchanged. It does not
reorder or rewrite the source. `csv.decode_typed@1.0.0` takes a `schema`
object mapping exactly the header names to `string`, `int64` or `bool`.
It does not infer types or trim data. Integer cells use canonical signed
decimal and retain both int64 boundaries; booleans are the exact lowercase
strings `true` and `false`. Header names are unique and nonempty.
Quoted commas and newlines are supported; invalid quotes, widths and
unexpected headers are rejected. The operations are pure and bounded.

`csv.export_typed@1.0.0` writes `rows` in the explicitly declared
`columns` order using the same exact `schema`. Missing or extra fields
and mismatched value types are rejected. Accepted values survive
`csv.decode_typed` unchanged, including one-column empty rows,
multiline LF strings, quoted text, booleans and signed int64 endpoints.
The strict exporter refuses carriage returns and text the CSV safety
policy would rewrite, instead of silently changing it. It writes CSV
text only, not a spreadsheet file; spreadsheet software may infer
types independently. See the [exact roundtrip](../examples/typed-csv-roundtrip).


```sh
go run ./examples typed-csv
```

## Decode and export a typed delimited table

`dsv.decode_typed@1.0.0` and `dsv.export_typed@1.0.0` use the same strict
schema and size limits as the typed CSV operations, with an explicit
`delimiter` of `tab`, `semicolon`, or `comma`. Both keep exact int64 and
boolean values. Quoted separators, literal quote escaping, and quoted
multiline values work; mismatched headers or widths and invalid typed
cells are rejected. Export never writes a file and refuses text it would
otherwise have to alter for safe spreadsheet use.

See the [TSV-to-semicolon example](../examples/delimited-table-transfer).
The result is delimited text, not a spreadsheet type declaration.

## Reshape records without losing nulls

`records.project_mapping@1.0.0` takes `rows` and a `columns` object from
destination names to source names. It reads all values from the original
row, so swapping names or copying the same source to multiple destinations
is well defined. A missing mapped field is invalid; null is a value.
`records.drop_columns@1.0.0` removes exactly the named `columns` and takes
a `missing` policy: `error` requires each named column on each row;
`ignore` does not. `records.fill_missing@1.0.0` adds `defaults` only
where the key is absent. It leaves explicit null and existing values as-is.

All preserve row order and do not coerce values. Operations are bounded
by 4,096 rows, 128 requested directives, 256 fields per row and 1 MiB output.

```sh
go run ./examples record-shape
```

## Apply or reverse a change to an ordered array

`array.splice_diff@1.0.0` compares two bounded arrays. It preserves
their common leading and trailing elements and describes one contiguous
replacement using `index`, `remove`, and `insert`. It is not a
general edit script. The patch also gives exact content pins for
the canonical before and after arrays.

`array.splice_apply@1.0.0` accepts a base array and the full patch.
It checks the base, the removed values and the result pin before
returning an updated array. A stale or inconsistent patch is rejected
without modifying the input. `array.splice_invert@1.0.0` swaps the
two parts and their pins so an accepted change can be reversed.
Pins check consistency; they do not authenticate the patch or hide data.

```sh
go run ./examples ordered-sequence-patch
```

## Validate, transpose or reorder a rectangular matrix

`array.matrix_shape@1.0.0` returns `{rows,columns}` for a bounded nested
array. `array.matrix_transpose@1.0.0` exchanges those axes without
converting cell values. `array.matrix_columns@1.0.0` accepts a nonempty
array of unique zero-based integer indices and retains the requested
column order. Nulls, nested values and exact int64 cells are preserved.

An empty matrix has shape 0×0. Nonempty matrices require equal
positive row widths; ragged and nonempty zero-width matrices fail.
Both dimensions are limited to 512, total cells to 16,384, and
canonical input and output to 1 MiB. These are local data operations
and do not write a spreadsheet.

```sh
go run ./examples exact-matrix-views
```

## Typed record order, dense rank and partitioning

`records.order_by@1.0.0` sorts rows stably using an ordered array of
`{field,kind,direction,nulls}` descriptors. Supported kinds are
`int64`, `bool` and `string`; there is no coercion. Directions
are `asc` and `desc`, and null handling is explicitly `first`,
`last` or `error`, independent of direction. Missing fields
are invalid. Strings use bytewise order rather than locale.

`records.dense_rank_by@1.0.0` uses the same ordering and returns
`{rank,row}`, starting at 1. Equal key tuples share one rank and
keep input order; the next distinct key increments rank by one.
`records.partition_by@1.0.0` accepts `{field,kind}` descriptors
and returns `{key,rows}` in first-encounter key order. Null is
a valid partition key; missing is not. Rows within each group keep
their original order.

```sh
go run ./examples typed-record-order
```

## Move selected fields between wide and long records

`records.unpivot_fields@1.0.0` takes wide `rows`, selected ordered
`keys`, and selected ordered `fields`. It emits one
`{key,field,value}` row per selected field, preserving row and field
order. Every selected field must exist; explicit null remains a value.
`records.pivot_fields@1.0.0` accepts exactly that long shape and
reconstructs the selected columns in first-seen key order. It rejects
duplicates and incomplete groups instead of guessing which value to use.

Key tuples are typed: integer 1 and string "1" stay different.
Nested non-key values and exact signed integers survive the round
trip. Unselected wide columns are omitted. Both operations are pure
and bounded and do not modify a table or spreadsheet file.

```sh
go run ./examples typed-record-pivot
```

## Observe schema drift without inferring a contract

`quality.observed_schema@1.0.0` profiles all fields in a records array:
`field`, total `rows`, `present`, `missing` and counts by native JSON
kind. The explicit value null is present and has its own kind; absence
increments missing. Nested objects and arrays are counted by their
outer kind without exposing their values.

`quality.compare_observed_schema@1.0.0` compares two such tables.
It reports added, removed and changed fields in exact name order.
For shared fields it detects newly optional or required presence and
a change in the set of observed kinds; a difference in frequency alone
does not count as drift. Profiles are observations, not a suggested
schema or approval to modify the data.

## Guarded JSON object edits

- `json.diff_leaf_changes` accepts before and after objects, returning sorted records with literal string-key path arrays and before/after states. A present state has a value (including explicit null); absent has none. It descends when both values are objects; arrays and objects added or removed as a whole stay atomic.
- `json.apply_checked_changes` accepts document and changes. It checks each old value against the unchanged input, rejects overlapping edits and stale or invalid paths, and returns a new object only on success. Unrelated fields are preserved; it is not an authentication or whole-document equality check.

Run the guarded-json-edits example to exercise literal empty keys, slash, tilde, signed int64 boundaries, and absence vs null.

### Exact sequence continuity

`records.sequence_dedup` and `records.sequence_gaps` take records, an
int64 sequence field, and inclusive `first`/`last` bounds. Deduplication
sorts records by sequence and folds only copies with the same normalized
record. Different payloads with one sequence number are ambiguous and fail.
The gap atom requires unique numbers, and reports ordered inclusive ranges
without enumerating missing values. Consecutive numbers at either signed
int64 boundary are checked without wraparound. Missing or wrong-typed
numbers and out-of-bounds records fail rather than being ignored.

The `telemetry-sequence-audit` program composes the two atoms with the static
table renderer. It reports gaps [0, 1] and [3, 5] from an unordered synthetic
feed with a single equivalent retransmission, without sending or changing
any telemetry.

### Validate nested JSON against literal shape rules

`json.validate_structure` reads a bounded JSON string and an explicit shape
object. Scalar types are string, int64, bool and null. Object rules declare
their fields, required names and whether other keys are allowed. Array rules
declare one item shape. A nullable flag allows explicit null; required keys
still have to exist. Every rule is checked before scanning the data, including
rules for absent optional fields.

The result is an ordered list of literal paths and expected/actual kinds,
never input scalar values. An empty list means that the document matches
this shape. Malformed documents or shapes and exceeded limits are separate
errors with no partial report. This is not general JSON Schema or OpenAPI
validation: no references, patterns, external files or code evaluation.

The `typed-structure-diagnostics` scenario compares a clean synthetic
document and a draft with four independent discrepancies. Nullable null
and absent optional fields are accepted; a required null is not treated
as missing.

### Read selected descriptive mail headers from literal text

`mail.header_values` reads archived message text supplied directly as a
string; it does not open an inbox or file. Its fixed allowlist is subject,
date, message-id, mime-version and content-type. Names compare in ASCII
without case and are returned in the requested order; repeated selected
header values retain arrival order. Missing names are omitted. Folded
values are joined with spaces, without encoded-word decoding.
Requesting address headers is rejected.

`mail.declared_media_type` returns only the declared lowercase media
type without its parameters, or null if none is declared. A duplicate
Content-Type is a conflict. The parser accepts a bounded header region
with consistent CRLF or LF and requires an explicit blank separator. It
rejects malformed headers rather than silently interpreting them.
Everything after the separator is ignored. It never reads attachments,
resolves resources or delivers mail, and is not a full MIME validator.

In the `literal-mail-metadata` fixture, the selected subject and literal
Content-Type are returned along with the normalized media type; neither
the address nor the body appears.

### Inspect exact line changes without applying a patch

`text.line_diff` accepts two bounded decoded UTF-8 strings and emits
coalesced equal, add and remove ranges. Each row contains zero-based
half-open line indexes for each side and the original line text.
LF terminates a line, CRLF remains exact, a bare CR remains data, and
a final LF does not create a phantom empty line. A terminator change
therefore remains a visible edit.

The implementation keeps a bounded longest-common-subsequence matrix;
equally short edit choices consume the bytewise lower next original line.
It is deterministic, not locale-aware. The example reconstructs both
inputs exactly from the audit. It does not apply a patch or access any
file. Oversize input, matrix or encoded result fails with no partial audit.

### Preview the current CSV export escape policy

`csv.export_escape_locations` reports only integer row and column
coordinates where the existing CSV exporter would alter selected text.
It applies the exporter's existing policy; it does not output names or
cell contents, evaluate data, or write a file. Row 0 is the selected
header, data rows start at 1, and columns are zero-based in the supplied
order. Unselected values are not inspected. Invalid selected projections or
exceeded bounds fail without a partial result.

The preflight fixture compares those coordinates with the actual native
exporter on synthetic text. This is an advisory description of the
current transformation, not a guarantee about how any spreadsheet
program will interpret a file.

## Inspect and decode a fixed-width UTF-8 report

Both `fixedwidth.inspect@1.0.0` and `fixedwidth.decode@1.0.0` take
`text:string`, `width:int64` in bytes, and `fields:records`. Each field
provides exactly `name`, `start_byte`, and `end_byte`. Names are unique,
gaps are allowed, and half-open byte ranges must not overlap. Input has
uniform LF or CRLF framing, with an optional final delimiter.

`inspect` returns ordered diagnostics without the original row contents.
`width_mismatch` reports a one-based line number; `split_utf8` also reports
the field name. `decode` refuses any diagnostic and returns no partial
rows. On success it preserves each field's spaces and sign/padding as
literal strings. It does not infer a schema or coerce numbers.

The [audit fixture](../examples/fixedwidth-audit/flow.loom.json) reads a
multibyte site code, preserves a leading space in quantities, and
diagnoses both a cut through a Unicode code point and a short row.

### Turn a nested array into report rows

`records.expand_array_field@1.0.0(rows, field, item_field, index_field)`
emits one row per array value, keeping parent columns and replacing the
original array with the item and its zero-based position. Parent and item
ordering are preserved. An empty array produces no rows; a missing,
null or non-array field is rejected. A null **element** is retained.
Output names must be distinct and cannot overwrite an existing column.
Input and output are limited to 4,096 rows; emitted JSON to 1 MiB.

The [attachment example](../examples/nested-attachments/flow.loom.json)
projects an index of URL and parent ID from nested photo arrays. It
does not fetch or open the URLs.


## Prepare a SQLite batch without a connection

The [SQLite batch example](../examples/sqlite-prepare-batch) produces one
controlled insert statement and its bound parameters. It accepts
nonempty, exact rows with string, bool, int64 and null values, up to 64
columns, 999 scalar parameters and 512 KiB of encoded parameter data.
It deliberately never accepts arbitrary SQL or touches a database.
Executing such a plan is a separate, authorized action for a trusted host.


`sql.sqlite_select_plan@1.0.0` prepares a bounded read from one named
table. Its `where` records combine by AND: `eq`, `ne`, `lt`,
`le`, `gt`, `ge` bind non-null values; `is_null` and `is_not_null`
take no value. The `order` list uses `{field,direction}` with
`asc` or `desc`. Values, limit and offset are bound, never
inserted into SQL text. An offset needs an explicit ordering; choose
a unique sort key for stable pagination. Authorization and database
costs belong to the host even for a prepared read.

## Keyed interval audit

`quality.audit_keyed_intervals_int` audits saved half-open integer spans per exact typed key. Touching spans form one component without an overlap. An overlap hit counts a later sorted row once against the prior interval with the furthest end, not every overlapping pair. Gaps are internal to each key; no endpoint subtraction or gap duration is inferred. Counts include invalid rows separately. Witnesses are capped and identify only 1-based source rows and first-seen valid group ordinals, not keys or endpoint values. See `examples/keyed-interval-audit`.

### Fixed-clock session completeness

`quality.audit_session_buckets_int@1.0.0` checks a regular observation grid
against one explicitly selected continuous session. All input and output
timestamps are signed int64 in the same caller-defined units. The half-open
`[start,end)` must be aligned to the `origin` and positive `width`;
`width` must be divisible by positive `step`. Session bounds
`[session_start,session_end)` are independent, nonempty and may be unaligned.
The caller specifies a nonempty session label (at most 128 UTF-8 bytes)
and distinct calendar and exchange trade-date fields (both ISO YYYY-MM-DD).
Each row contains exactly `time`, `session`, `calendar_date`, `trade_date`.
The timestamp represents the start of one observed grid slot. Supply a single
stream with verified date and session metadata; the atom never consults a calendar.

The output includes every requested full bucket in ascending time order,
even if nothing was observed: `start`, `end`, `expected`, `observed`,
`matched`, `missing`, `mismatched`, `inside_session`, `complete`.
Matching requires all three labels to match. A bucket is complete only
when it lies wholly within the supplied session bounds and every expected
slot has exactly one matching observation. Duplicates reject the invocation
with conflict, malformed/off-grid/out-of-range input rejects as invalid,
and limits reject without a partial result (16,384 slots and rows, 4,096
buckets). The atom does not verify price data or establish trading validity.
See `examples/session-bucket-audit`.

### Temporal split leakage preflight

The transparent [temporal split audit](../examples/temporal-split-audit)
composes existing pure operations instead of adding a new extractor or
opaque research atom. From one typed records input it checks three declared
chronological partitions, compares all three cross-partition pairs for exact
identifier reuse and half-open dependency-window overlap, and reports failures
of `end <= observed <= available <= decision`. Earlier decisions must also
precede or touch the next partition's first dependency window. The formula's
boolean output is eligibility for further review under this conservative
declared-data policy, not proof that the source metadata is correct or that
the research is unbiased. The included offline CLI checker verifies identical
text/JSON execution against synthetic positive, negative and refusal cases.

### Align explicitly declared table headers

`table.align_headers@1.0.0` takes `headers:array` and an ordered
`columns:records` declaration of `{name,kind,aliases}` for string, int64
or Boolean columns. The canonical name is also an accepted literal spelling.
All columns are required. Alias ownership is unique across the entire
declaration, including implicit names. Duplicate headers or malformed
declarations reject rather than choose a value. Exact case and whitespace
are significant; empty, wholly whitespace, control-bearing or replacement-
rune (U+FFFD) names are invalid. Refusing the latter avoids accepting a
potentially lossy prior decoded spelling. The bounds are 128 source headers and canonical columns, 128 bytes
per name and 16 explicit aliases per target.

A valid declaration can still reveal missing targets, unexpected headers
or simultaneous synonyms. The report makes these distinct and provides
no executable `mapping` or `source_schema` (both null) if any finding
exists. Only a clean mapping may feed strict typed decoding. It retains
the declared canonical schema and column order even in a diagnostic report.
The [two-source CSV formula](../examples/typed-table-header-alignment)
uses the existing CSV inspector, typed decoder, record projection,
concatenation and typed export around this atom. It preserves string IDs
and exact integers, not implied spreadsheet types or business identity.
No files are written and no data is silently discarded or inferred.


### Saved SQLite query-plan descriptions

`sql.sqlite_query_plan_projection@1.0.0` takes supplied `records` from
one explicitly supported four-column SQLite `EXPLAIN QUERY PLAN` profile:
exact `id,parent,notused,detail` fields. Node IDs must be positive distinct
int64s, parent is a nonnegative int64 (zero denotes a root), the auxiliary
`notused` value is an opaque signed int64, and detail is nonempty UTF-8 text
without NUL. It validates the supplied acyclic parent forest, accepts children
before their parents, computes root-relative depth (root 0) and preserves
input order and all four original field values. Added `kind` is solely an
exact case-sensitive prefix label (`SCAN `, `SEARCH `,
`USE TEMP B-TREE `, or `other`). Empty input returns an empty capture,
not evidence that a plan exists. Bounds: 1,024 rows, 2,048 detail bytes,
maximum depth 64 and 1 MiB serialized output. Malformed, conflicting,
oversized or canceled input returns no partial projection.

The [saved SQLite query-plan comparison](../examples/sqlite-query-plan-review)
projects two captures and compares the multiset of literal `kind,detail`
rows via existing record atoms, deliberately excluding planner-assigned IDs
only in that comparison. A separately executed test harness obtains real
synthetic plans from an in-memory SQLite database before and after a local
index creation. This does not evaluate a query's runtime, prove actual
table/index access, authenticate plan text, compare hierarchy/order as
semantic identity, or give security/performance/migration advice. SQLite
versions can change this diagnostic format. The atom never opens a database,
executes SQL, writes files, or connects to another service.

## Reproducible group bucket assignment

`records.assign_group_buckets@1.0.0` takes `rows:records`, a literal
top-level string `field`, nonempty caller `namespace:string`, and
`bucket_count:int64` from 2 to 128. Each supplied row must have a
nonempty string identity at that field; no coercion or Unicode
normalization. Field and group strings are capped at 128 UTF-8 bytes,
namespace at 256. Invalid UTF-8 and U+FFFD are refused in these identity
strings because the generic JSON decoder can replace malformed escapes
with that character. Other row fields do not affect assignment.

Hash the bytes `atomloom/records/group-buckets/v1` followed by one NUL,
then namespace and group, each prefixed by its unsigned four-byte
big-endian UTF-8 byte length. Interpret the full SHA-256 digest as an
unsigned big-endian integer and take its remainder modulo bucket count.
The result is a sorted (UTF-8 byte lexicographic order) array of unique
`{group,bucket,count}` records; bucket indexes are zero-based. Empty rows
produce an empty array. Exact duplicate group strings always receive
the same bucket given identical namespace and count. Reordering or
adding rows does not change existing bucket assignments; counts can change.
Up to 8,192 rows and 4,096 distinct groups, at most 1 MiB of serialized
output; invalid inputs, limits or cancellation produce no partial result.

The [two-step example](../examples/reproducible-group-buckets/) joins
the mapping back to the original observations. This supports transparent
grouped research cohorts or processing batches; it does not guarantee
balance, randomness, a changed assignment under another namespace,
independent observations, absence of look-ahead/leakage, or validity of
the resulting experiment. The group definition and choice of cohort
remain explicit caller decisions.

## Purge complete samples with overlapping holdout windows

`records.purge_overlapping_windows_int@1.0.0(candidates: records, holdout: records)`
accepts at most 2,048 records in each array. Every record must have
exact signed int64 `start` and `end` with `start < end`; extra fields
are allowed. Intervals are half-open on the same caller-chosen tick
axis. A candidate intersects a holdout precisely when
`candidate.start < holdout.end && holdout.start < candidate.end`.
No subtraction or endpoint extension is used; touching boundaries do
not overlap and signed extrema are valid.

The output is `{kept,excluded}`. Kept records are originals; excluded
records have `row` (the original candidate), `candidate_ordinal`,
`first_holdout_ordinal` (zero-based positions in the supplied arrays),
and exact `overlap_count`. The first holdout is first in original
input order, not earliest start time. Duplicate holdouts count as
separate overlaps; duplicate candidates remain distinct. Each output
array preserves candidate input order, with extra candidate fields
unchanged as decoded JSON values (including exact int64 and nested values), not
raw source bytes, key ordering, lexical spellings or malformed Unicode escape
representations. Empty input arrays are allowed. Malformed windows, output
above 1 MiB, limits or cancellation refuse without a partial result.
Pairwise scanning is bounded by 2,048 × 2,048 comparisons and checks
cancellation inside the scan.

Unlike geometric interval subtraction, this operation discards an entire
candidate sample with any overlap. The [three-step example](../examples/purge-holdout-windows/)
uses saved fictional windows. Callers must define all relevant information
windows, embargo and group policies separately. The operation does not
establish truthful timestamps, independence, leakage-free evaluation,
future performance or any financial return.

### Resolve fields by declared source priority

`records.resolve_fields_by_source@1.0.0(rows, rules)` reconciles supplied
scalar observations under explicit, per-field source preference rules.
Every input row is a closed object with `key` (string), `source`
(string), and `values` (object). Each (key,source) pair may occur once.
Every rule is a closed object with `field`, `kind` (string, int64,
or bool), `sources` (a nonempty ordered list of unique source labels,
most preferred first), and `null_policy` (skip or prefer). Fields are
unique across rules. Unknown source labels, unknown fields, a field
supplied by a source not permitted for that field, and non-null values
of the wrong exact type are rejected. Null is allowed under either policy.

For every distinct key, return a row with `key` and `fields`, containing
one cell per rule. Keys and fields are sorted by literal UTF-8 byte order,
independent of input ordering; source priority order remains as supplied.
Each cell reports `field`, `state` (missing, null, or value),
`source` (selected label or null), `value` (selected scalar or null),
`eligible_count` and `disagrees`. Missing fields are never candidates.
Under skip, explicit null is not a candidate; under prefer, null is a
candidate with its declared source priority, not priority over all
other labels. Select the first eligible candidate and report whether
any other eligible candidate differs by exact scalar equality, including
null where applicable. False, zero and empty string are present values.
A missing cell has null source/value, zero count, and no disagreement.

Limits are 4,096 rows, 1–64 rules, 1–16 labels per rule, and at most
32,768 key×rule-source cells (distinct keys times the sum of source
counts in all rules). Keys are nonempty ≤256 UTF-8 bytes, field names
and source labels are nonempty ≤128 bytes, string values ≤4,096 bytes.
Literal matching uses no normalization/case folding; U+FFFD is
conservatively refused in all such strings because the core JSON
decoder can produce it for a malformed surrogate. The atom refuses
compact JSON output beyond 1 MiB, malformed inputs, duplicate keys per
source, duplicate rules/labels, or cancellation without partial results.
Valid empty rows yield an empty records array.

The report records only what the supplied priority rules select. It
does not establish source truth, freshness, identity, causality, or
permission to modify a registry. It does not collect data or mutate
inputs. See [the editable synthetic example](../examples/source-field-resolution/README.md).

### Advance a supplied sequence frontier

`records.advance_sequence_frontier_int@1.0.0(state, seen)` reconciles
an explicit caller-supplied sequence coverage state with a later batch.
The closed state object comprises signed int64 `first`, `last`
(inclusive fixed domain, first ≤ last), `next` (signed int64 first
not-yet-observed tick in the domain or null for an exhausted domain),
and `pending` (array of closed `{first,last}` signed inclusive ranges).
Treat all domain ticks strictly before next as already observed; a null
next means all domain ticks are already observed and pending must be
empty. Pending ranges must be strictly beyond next, within the domain,
nonempty, sorted and neither overlapping nor adjacent. No missing
field or extra record key is allowed.

The `seen` array contains exact signed int64 ticks inside the fixed
domain, possibly repeated and out of order; empty is valid. Count each
first previously unseen tick once in `new_unique`, and all remaining
observations (old prefix, old pending, or duplicate of a newly seen
tick in this batch) in `already_seen`. Merge new observations with
pending ranges, consolidate overlapping/adjacent ranges, and advance
next only through contiguous coverage starting at the previous next.
Return `{state,new_unique,already_seen}` with canonical new state;
replaying the same batch leaves state unchanged and classifies every
observation as already seen. Exact signed adjacency and comparisons
use guarded arithmetic without enumerating previously supplied ranges.

Limits are 1,024 input pending ranges, 4,096 batch ticks (hence at most
5,120 pre-compaction ranges), 1,024 resulting pending ranges, and
1 MiB compact JSON output. Over-limit, malformed or canceled inputs
return no partial result. This atom only calculates coverage relative
to a caller-asserted prior state; it cannot verify historical
observations, source completeness, producer identity, live delivery,
or transactional/persistent commit. It does not acknowledge a source
or write a checkpoint. See [the synthetic incremental example](../examples/sequence-frontier/README.md).

### Ordered batch and lineage diagnostics

The following pure operations accept only supplied observations. They do
not contact sources, infer freshness, acknowledge processing, or mutate
state. All result ordinals are zero-based. Record arrays are at most
4,096 rows unless otherwise noted, compact JSON result cap 1 MiB;
malformed, oversized, conflicting input or cancellation refuses output.

- `records.audit_arrival_order_int(ticks)`: up to 2,048 exact signed int64
  ticks in arrival order; counts all earlier>later inversion pairs, equal
  pairs, later ticks strictly below the prior high-water tick, and first
  inversion (scan by later ordinal, then earlier ordinal) or null.
  Does not infer whether a gap or reorder was caused by the source.
- `records.audit_append_prefix(before,after)`: structural equality of
  ordered records, combined input compact JSON cap 1 MiB. Reports counts,
  common prefix length, state unchanged/appended/truncated/mutated, number
  appended only if full old prefix remains, and first changed or missing
  old ordinal (null if no old prefix lost). No inferred append-only proof
  beyond these two supplied arrays.
- `records.audit_idempotent_batch(baseline,batch)`: closed rows with
  nonempty literal string id ≤256 bytes and payload (any decoded JSON).
  Baseline ids must be unique. Combined input compact JSON cap 1 MiB.
  For each batch ordinal, compare to baseline or first new occurrence:
  new, replayed (structural equal payload), conflicting (different).
  A conflict never replaces the comparison value. Return counts and
  ordinal statuses only; no actual deduplication, write or acknowledgement.
- `records.audit_revision_forks_int(rows)`: closed key (nonempty literal
  UTF-8 string ≤256 bytes), signed int64 version, previous (signed int64
  or null). Unique key/version pair required. Original ordinal output
  state root (null), nonincreasing (previous >= version), missing_predecessor
  (smaller predecessor absent under same key), or linked. Only valid
  linked edges count toward successor_count/fork (>1); linked rows
  include predecessor_ordinal, otherwise null. This is supplied lineage,
  not proof of completeness or causation.
- `records.partition_value_runs(rows,field,kind)`: contiguous runs of
  identical exact scalar field (string/int64/bool), with absent and null
  distinguished. Field name nonempty ≤128 bytes, string value ≤4,096
  bytes, empty string valid. Returns first/end half-open ordinal bounds,
  count, state missing/null/value and value. Other row fields are ignored.
  Literal identifier/value strings in these contracts reject U+FFFD
  conservatively because malformed surrogate escapes can decode to it.


### Saved event/state reconciliation

These pure operations process supplied records; none confirms event
provenance, historical availability, actual delivery, authorization,
external state or freshness. All records described below are closed
objects, names/labels are nonempty literal UTF-8 strings ≤256 bytes
(reject U+FFFD conservatively), ordinals zero-based. Each input record
array or tick array is limited to 4,096, compact output to 1 MiB.
No partial result on malformed, over-limit/conflicting input or cancellation.

- `records.audit_event_watermarks_int(ticks,allowed_lateness)`: signed
  int64 ticks in arrival order and nonnegative int64 allowed lateness.
  Per ordinal output prior_highwater (null initially), highwater (maximum
  observed tick through this row), lag = max(0, prior highwater − tick)
  as exact wide decimal string, state first/on_time/late (strictly above
  allowed lateness is late). No producer or live stream watermark implied.
- `records.match_lifecycle_ids_int(starts,ends)`: each side contains
  unique id and signed int64 at. Output per id sorted literal UTF-8,
  states start_only/end_only/reversed/matched, start_ordinal/end_ordinal
  null when absent, duration exact wide nonnegative decimal string only
  for matched (end at ≥ start at). No inferred lifecycle for orphan rows.
- `records.audit_group_cardinality(rows,rules)`: observed rows contain key;
  nonempty unique declared rules contain key, int64 min/max with
  0 ≤ min ≤ max. Sorted union of keys reports count, declared bounds
  (null if unknown), state below/above/within/unknown_group. Declared
  but missing groups have count zero. Duplicate observation rows count.
- `records.reconcile_group_totals_int(left,right)`: closed key/value,
  value exact signed int64. Sorted union of keys reports left/right counts
  and exact wide signed decimal-string totals (null absent), delta right
  minus left only when both sides supplied, state equal/different/left_only/
  right_only. A present sum of zero is not absence. Duplicate rows count;
  no monetary/unit consistency or correctness is inferred.
- `records.audit_state_chain_int(rows)`: key, signed int64 at, before,
  after. Sort by tick within each key; duplicate key/tick refuses even
  identical records. Output in original order with ordinal,
  predecessor_ordinal (null if first), and state first/continuous/
  discontinuous (previous after equals current before exactly). No
  inferred initial state, policy or causal validity.


### Manifest, causal, queue and budget audits

Pure calculations on caller-provided data. No live delivery, source
provenance, causal inference, actual queue mutation, scheduling, payment
or budget enforcement. Each input collection ≤4,096, compact output
≤1 MiB, malformed/oversized/conflicting/canceled input refuses without
a partial result. All ordinals zero-based, literal identifiers nonempty
valid UTF-8 ≤256 bytes (U+FFFD conservatively rejected).

- `records.audit_ordered_manifest(expected,observed)`: expected unique
  ordered identifier array, observed may repeat. Count matched_unique,
  unexpected_observations (all unknown observations), repeated_observations
  (all repeats, including unknown, so flags may overlap), and inversion
  pairs of first observed known identifiers relative to expected order.
  Missing IDs listed in expected order; issues contain original ordinal
  and unexpected/repeated booleans for flagged observations.
- `records.audit_causal_links_int(events,links)`: unique event id/at
  (signed int64) and unique directed from/to links with nonnegative
  int64 min ≤ max delay; self links rejected. Per link original ordinal,
  delay exact signed wide decimal string or null if endpoint absent,
  state within/below/above/from_missing/to_missing/both_missing.
  Only checks supplied endpoint delay, not proof of causality or DAG.
- `records.audit_fifo_queue(initial,events)`: initial unique pending IDs
  and events {id,op} with enqueue/dequeue. Replay valid operations in
  caller order, repeated active ID enqueue, unknown dequeue, or dequeue
  behind head are flagged without changing the modeled queue. Completed
  IDs may be enqueued again. Return per-event ordinal, state accepted/
  duplicate_enqueue/unknown_dequeue/out_of_order, head_before (null if
  empty), pending_count, and final ordered pending IDs. This is a local
  hypothetical replay only.
- `records.plan_capacity_batches_int(costs,capacity,max_count)`: ordered
  exact nonnegative int64 costs each ≤ positive int64 capacity,
  1 ≤ max_count ≤4,096. Greedily extend each contiguous batch as far as
  both constraints permit; no reorder or item splitting. Output first/end
  half-open ordinal, count, total int64. No external scheduling or optimal
  packing claim beyond this fixed order and greedy maximal prefixes.
- `records.audit_cumulative_budget_int(initial,minimum,maximum,movements)`:
  exact signed int64 initial and bounds minimum≤maximum; signed int64
  movements in supplied order. Return initial_state, rows (ordinal,
  exact wide balance as signed decimal string, state within/below/above),
  final_balance, and violations (count of movements ending outside bounds,
  initial excluded). Bounds inclusive. No payment/financial action.


### Snapshot revisions, cutoff and ancestry

Pure audits over caller-provided records, ≤4,096 per collection, compact
result ≤1 MiB, original ordinals zero-based, literal nonempty string keys
≤256 UTF-8 bytes with U+FFFD conservatively refused. Closed record
schemas, exact signed int64 versions/times; malformed, over-limit,
conflicting or canceled input refuses without partial result.

- `records.audit_snapshot_revisions_int(before,after)`: each closed
  key/version/payload record, key unique per side, payload any decoded
  JSON; 1 MiB combined compact input cap. Sorted union of keys returns
  before_version/after_version (null absent), payload_changed (exact
  structural comparison, null if either absent), and state added,
  removed, forward, regression, unchanged, same_version_conflict.
  Forward/regression compare version regardless of payload. These are
  observed snapshot differences, not proof of sale, truth or freshness.
- `records.audit_bitemporal_cutoff_int(rows)`: closed observed,
  available, decision fields. Output ordinal/state, priority:
  invalid_chronology if available < observed, future_observation if
  observed > decision, not_available if available > decision, else
  eligible (inclusive equality). Checks reported timestamps only,
  no independent availability or leakage prevention guarantee.
- `records.trace_revision_ancestry_int(rows,key,head)`: closed
  key/version/previous (previous exact signed int64 or null), unique
  key/version globally. Trace the selected supplied key/head through
  explicitly listed predecessors, strictly decreasing versions only.
  Result path contains original ordinal/version, state root (null
  predecessor), missing_head, missing_predecessor, nonincreasing.
  stop_version null at root, otherwise missing or nonincreasing version.
  Other forks are not chosen or resolved; absence of listed ancestry
  is not evidence of actual deletion or incomplete provider history.
