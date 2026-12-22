# Sparse worksheet XML, local subset

`worksheet.decode_sparse@1.0.0` accepts one caller-supplied XML string in the SpreadsheetML transitional namespace `http://schemas.openxmlformats.org/spreadsheetml/2006/main`. It does not discover sheets, read files or ZIPs, follow package relationships, evaluate workbook formulas, or run macros. If the owner supplies a ZIP with known contents, the stock `archive.zip_read_text` atom may supply the text of an explicitly named member. This is a bounded extraction subset, not an XLSX workbook reader or a conformance claim.

Accepted structure is one `worksheet` containing exactly one `sheetData`. Each `row` has only the canonical positive decimal `r` attribute. Row numbers may be sparse but must strictly increase, from 1 through 1,048,576. Each `c` has a required matching uppercase A1 address in `r`, with column A through XFD in strictly increasing numeric order. It may optionally have one `t` attribute:

| Cell type | Exact content | Result kind |
| --- | --- | --- |
| absent or `n` | one `v` with canonical signed int64 decimal | `int64` |
| `b` | one `v` containing exactly `0` or `1` | `bool` |
| `inlineStr` | one `is` with one literal `t`, optionally `xml:space="preserve"` | `string` |

All result rows are `{row, column, address, kind, value}` with 1-based signed int64 coordinates, original address string, and exact typed value. There is no padding or invented empty cell; explicit empty inline text stays an empty string. The parser follows XML line-ending normalization (literal CRLF and CR become LF; a numeric character reference for CR remains CR). Inline text is not trimmed, rendered, interpreted as markup or followed as a link.

Unsupported children and attributes, shared strings, decimals/dates, styles, formulas even with cached values, rich runs, wrong namespaces, duplicate or unordered cells and row conflicts reject the operation. Comments, processing instructions (including XML declarations) and DTDs are outside this strict profile and rejected. Use a worksheet member matching the subset, not an arbitrary Excel export. Whitespace between elements may only be XML whitespace. No archive writing, extraction to disk, macros or outbound actions are available here.

Limits: 256 KiB XML text, 512 actual row elements, 2,048 cells, 8 KiB of decoded text per value, and 512 KiB encoded result. The shared XML parser also limits nesting depth and lexical tokens.
