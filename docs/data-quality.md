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
