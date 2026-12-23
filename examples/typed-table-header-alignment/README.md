# Align two differently named typed CSV tables

Two fictional suppliers export the same table contract with different
header names and order. Instead of guessing synonyms from values, the
caller supplies three canonical columns and their accepted literal aliases.
The formula inspects each CSV, audits its header mapping, asserts that both
mappings are complete, strictly decodes the original named columns, projects
them to the canonical names, concatenates rows in source order, and exports
a new canonical typed CSV string.

Run either editable formula representation:

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input.json
```

The fixture preserves leading-zero identifiers, both signed int64 limits,
zero, and Boolean values. No source files are written; the output is
`rows:records`, `csv:string`, and both exact alignment reports
(`left_alignment:object`, `right_alignment:object`). It does not deduplicate
records, reconcile business identities, validate nonblank string values,
or verify provenance. Rows from the left source precede the right source.

The supplied header-only fixture has two valid headers but no data rows;
it yields an empty records array and the canonical CSV header. A missing
header or invalid typed cell causes the formula to stop without a report.
An empty or whitespace-only string **cell** is not a missing column: existing
strict typed CSV rules preserve it exactly, while a blank int64/Boolean is
invalid. Existing CSV parsing treats physically blank lines as no row.
The strict exporter quotes every field; it refuses dangerous spreadsheet
text and lossy CR characters instead of silently changing them.

## Diagnose a changed source header without transforming any rows

```sh
atomloom run-text audit.loom --input audit-input.json
atomloom run audit.loom.json --input audit-input.json
```

The dirty header has both `product_code` and `sku` for one target, lacks
quantity, and includes an unrecognized header. Its report enumerates all
three findings, not merely the first. No executable map or decoding schema
is returned. The caller must repair the explicit header contract or source
before running the merge.

### Inputs for the header atom

- `headers:array`: source header strings in observed order.
- `columns:records`: desired canonical order, each row exactly
  `{name:string,kind:string,aliases:array}`. Supported kinds are
  `string`, `int64` and `bool`. Every column is required, and its canonical
  name is an implicit accepted spelling. Its explicit alias list may be empty.

Names must be unique nonempty UTF-8 strings, at most 128 bytes, not wholly
whitespace and without Unicode control characters or U+FFFD (the replacement
rune, refused even when explicitly present to guard against a lossy prior
decode). One recognized spelling
belongs to exactly one target globally, including implicit canonical names.
Matching is literal and case-sensitive. It never trims or normalizes an
observed header; leading/trailing whitespace is significant when explicitly
declared. Maximum 128 source headers and target columns and 16 explicit
aliases per target. Invalid types, duplicate raw names, invalid configuration
or conflicting alias ownership reject execution; malformed names are not
treated as a valid diagnostic result.

### Alignment output

The `ok` Boolean is true only when every target has exactly one recognized
header and no unrecognized source header exists. Missing names and ambiguous
targets are in canonical order; unexpected headers and each ambiguity's
header list are in original source order. A clean result includes
`mapping` (canonical name to source name) and `source_schema` (source names
to declared kinds). Both are null on any alignment issue; no partial map
is usable. `target_columns` and `target_schema` always describe the declared
canonical contract.

Run the actual offline acceptance harness with the independently recorded
trusted CLI SHA-256:

```sh
python3 check.py /absolute/path/to/atomloom --expected-cli-sha256 CLI_SHA256
```

