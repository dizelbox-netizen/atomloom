# Operation catalog

The CLI registers 66 pure operations. Reproduce the signatures with `go run ./cmd/atomloom atoms`. Each key below has version `1.0.0`. The table is derived from the registry exercised by `TestCatalog`.

All rows inherit the [runtime bounds](formulas.md). Invalid types, absent required fields, invalid patterns or malformed formats return `invalid_input`. Excessive sizes return `limit`. Conflicting IDs return `conflict`. HTML checks can return `source_unavailable`. No row grants access to a service.

| Operation | Required ports | Result | Effect |
| --- | --- | --- | --- |
| `csv.decode` | `text` string | records | pure |
| `csv.export` | `columns` array, `rows` records | string | pure |
| `html.extract` | `html` string | object | pure |
| `html.feed` | `html` string, `page` int64, `pages` int64 | records | pure |
| `integer.add` | `left` int64, `right` int64 | int64 | pure |
| `integer.multiply` | `left` int64, `right` int64 | int64 | pure |
| `json.decode` | `text` string | object | pure |
| `json.encode_array` | `value` array | string | pure |
| `json.encode_bool` | `value` bool | string | pure |
| `json.encode_int64` | `value` int64 | string | pure |
| `json.encode_money` | `value` money | string | pure |
| `json.encode_null` | `value` null | string | pure |
| `json.encode_object` | `value` object | string | pure |
| `json.encode_records` | `value` records | string | pure |
| `json.encode_string` | `value` string | string | pure |
| `jsonl.decode` | `text` string | records | pure |
| `logic.and` | `a` bool, `b` bool | bool | pure |
| `logic.equal_array` | `a` array, `b` array | bool | pure |
| `logic.equal_bool` | `a` bool, `b` bool | bool | pure |
| `logic.equal_int64` | `a` int64, `b` int64 | bool | pure |
| `logic.equal_money` | `a` money, `b` money | bool | pure |
| `logic.equal_object` | `a` object, `b` object | bool | pure |
| `logic.equal_records` | `a` records, `b` records | bool | pure |
| `logic.equal_string` | `a` string, `b` string | bool | pure |
| `logic.greater` | `a` int64, `b` int64 | bool | pure |
| `logic.has` | `field` string, `object` object | bool | pure |
| `logic.in` | `set` array, `text` string | bool | pure |
| `logic.less` | `a` int64, `b` int64 | bool | pure |
| `logic.not` | `a` bool | bool | pure |
| `logic.or` | `a` bool, `b` bool | bool | pure |
| `monitor.alerts` | `field` string, `limit` int64, `rows` records | records | pure |
| `monitor.changes` | `field` string, `rows` records, `terminal` string | records | pure |
| `monitor.crossed` | `base` int64, `current` int64, `threshold` int64 | bool | pure |
| `object.get_array` | `field` string, `object` object | array | pure |
| `object.get_bool` | `field` string, `object` object | bool | pure |
| `object.get_int64` | `field` string, `object` object | int64 | pure |
| `object.get_money` | `field` string, `object` object | money | pure |
| `object.get_object` | `field` string, `object` object | object | pure |
| `object.get_records` | `field` string, `object` object | records | pure |
| `object.get_string` | `field` string, `object` object | string | pure |
| `object.set_array` | `field` string, `object` object, `value` array | object | pure |
| `object.set_bool` | `field` string, `object` object, `value` bool | object | pure |
| `object.set_int64` | `field` string, `object` object, `value` int64 | object | pure |
| `object.set_money` | `field` string, `object` object, `value` money | object | pure |
| `object.set_null` | `field` string, `object` object, `value` null | object | pure |
| `object.set_object` | `field` string, `object` object, `value` object | object | pure |
| `object.set_records` | `field` string, `object` object, `value` records | object | pure |
| `object.set_string` | `field` string, `object` object, `value` string | object | pure |
| `records.concat` | `more` records, `rows` records | records | pure |
| `records.count` | `rows` records | int64 | pure |
| `records.difference_by` | `exclude` records, `key` string, `rows` records | records | pure |
| `records.group_count` | `key` string, `rows` records | object | pure |
| `records.join` | `key` string, `right` records, `rows` records | records | pure |
| `records.project` | `columns` array, `rows` records | records | pure |
| `records.sort_by` | `key` string, `rows` records | records | pure |
| `records.sum` | `key` string, `rows` records | int64 | pure |
| `records.unique_by` | `key` string, `policy` string, `rows` records | records | pure |
| `records.where_equal` | `equals` string, `field` string, `rows` records | records | pure |
| `text.concat` | `left` string, `right` string | string | pure |
| `text.contains` | `part` string, `text` string | bool | pure |
| `text.join` | `parts` array, `separator` string | string | pure |
| `text.match` | `pattern` string, `text` string | bool | pure |
| `text.trim` | `text` string | string | pure |
| `time.delta` | `end` string, `start` string | int64 | pure |
| `time.normalize` | `time` string | string | pure |
| `time.window` | `end` int64, `rows` records, `seconds` int64 | records | pure |

## Contracts

- `records.difference_by` requires unique, homogeneous string or integer keys on both sides and preserves left order. `records.unique_by` accepts `first`, `last` or `error`. Sorting is stable. Join uses unique right keys and emits matching pairs. Project keeps only the named columns. Sum and integer arithmetic reject overflow.
- `object.get_*` requires an existing field of the specified type. `object.set_*` returns a modified copy. Equality compares normalized values. Strings and IDs are case-sensitive. Regex matching uses Go syntax with a 1,024-byte pattern limit.
- JSON decoding expects one object. JSON Lines skips empty lines and accepts up to 50,000 objects. Each line is at most 65,536 bytes. CSV uses at most 256 named columns, enforces record width, and escapes formula-like cells when exporting for a spreadsheet. CSV input and output are intended for text fields.
- Time normalization accepts RFC 3339 with optional fractional seconds. Delta subtracts Unix seconds. Windows include events in `(end - seconds, end]` received by `end`. Alert emits once per key at the selected count. Change detection stops at the terminal status. A threshold crossing is an upward transition.
- HTML extraction omits script and style text. Links remain untrusted strings. Feed validates one current and complete section, page number, page count and number of articles. These checks detect format changes. Confidence in the source must come from the reader.
- `http.get@1.0.0` is registered only by an explicit host. It requires `network.get` and a URL string. It returns text for status 200, bounds decompressed content to 1 MiB, and checks each redirect against the origin allowlist. See `TestReaderAndFeed` for the local transport.
