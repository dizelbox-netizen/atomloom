# Saved binary record formats

These pure operations consume explicit caller-supplied canonical standard
Base64 bytes (≤256 KiB) or bounded structured values. Compact output
≤1 MiB; cancellation, malformed data or excess limits refuse wholly.
No database, server, SQL, commands, code, object hooks, external schemas,
files or runtime execution.

* `file.decode_bson_document@1.0.0(data:string) -> object`: strict single
  BSON document extent/terminator, ordered unique strict UTF8 keys,
  embedded documents/arrays (canonical array ordinal keys), UTF8 strings,
  binary subtype0, bool/null and int32/int64. Represent documents by
  {document:[{key,value}...]}, arrays as arrays, integers tagged
  {int32:n}/{int64:n}, binary {bytes_base64}; strings/bools/null literal.
  Reject other BSON types including JS/code, regex, floats and dates.
  Depth≤32 and ≤4,096 structural nodes including document/element
  traversal.
* `file.encode_bson_document@1.0.0(document:object) -> string`:
  exact inverse tagged subset; preserve field order, reject duplicate
  keys, NUL keys, invalid UTF8, raw untagged integers and undefined types.
  Canonical array ordinal keys and document lengths, output Base64
  decoded ≤256 KiB; same depth/node caps. No object instantiation.
* `file.decode_xdr_record@1.0.0(data:string,schema:records) -> object`:
  explicit closed ordered schema {field,kind}, unique names (≤128
  fields, names ≤128 UTF8 bytes), int32,uint32,int64,uint64,bool,
  string,bytes. Exact big-endian fixed words, bool0/1, length-prefixed
  string/opaque with zero 4-byte padding, strict UTF8 strings. Returns
  field object; unsigned64 decimal string, binary Base64, other ints
  int64. Exact single record extent; no RPC or server calls.
* `file.decode_avro_primitive_record@1.0.0(data:string,schema:records) -> object`:
  explicit ordered schema {field,kind} (≤128 fields); int,long,bool,
  string,bytes,null, canonical zigzag varints, int bounds, nonnegative
  byte lengths and strict UTF8. Bytes return Base64. Exact single
  primitive datum record (not OCF/container, schema resolution, arrays,
  unions or executable plugin).
* `file.decode_sqlite_record_payload@1.0.0(data:string) -> object`:
  single supplied SQLite record payload, canonical SQLite header and
  serial varints, serial0–9 (null, signed big-endian signed widths,
  real, constants0/1), reserved10/11 refused, serial≥12 variable blob/
  UTF8 text. Returns fields with serial,kind,value: integer exact int64,
  finite real bits_hex and reduced numerator/denominator strings, blob
  Base64, text strict UTF8. ≤4,096 fields, exact payload consumption.
  No SQL, page/cell dereference, schema, database or WAL access.
* `file.decode_resp2_value@1.0.0(data:string) -> object`: strict single
  RESP2 frame with exact CRLF/declared length, canonical signed int64
  integer, simple/error raw bytes tagged simple_base64/error_base64,
  bulk tagged {bulk:Base64|null}, array tagged {array:[...]|null}
  preserving null distinctions. Depth≤32, ≤4,096 nodes. No Redis
  connections, command execution, RESP3 types or pipelined frames.

Editable composition: encode a caller-provided tagged BSON document and
decode its exact bytes without a database:

```loom
loom 1;
formula review_saved_bson;
input document: object;
let data = file.encode_bson_document@1.0.0(document=$inputs.document);
let restored = file.decode_bson_document@1.0.0(data=$steps.data);
output data=$steps.data;
output restored=$steps.restored;
```
