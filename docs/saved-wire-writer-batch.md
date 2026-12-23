# Saved binary wire encoders and COPY framing

Six pure operations on caller-supplied values; binary ports/results
canonical standard Base64, decoded bytes ≤256 KiB and compact output
≤1 MiB. No RPC, database, SQL statements, Redis commands, files,
network or executed payloads. Invalid, oversized or canceled calls
refuse wholly.

* `file.encode_xdr_record@1.0.0(schema:records,values:object) -> string`:
  closed ordered schema {field,kind}, unique names ≤128 UTF8 bytes and
  ≤128 fields, exact closed values object. int32,uint32,int64,uint64
  (uint64 as canonical decimal string), bool, strict UTF8 string and
  bytes as canonical Base64. Big-endian words, length prefixes, zero
  4-byte padding, exact range checks; output Base64 XDR datum only.
* `file.encode_avro_primitive_record@1.0.0(schema:records,values:object) -> string`:
  same bounded ordered schema/value closure; primitive int,long,bool,
  string,bytes,null. Encode canonical zigzag varints, boolean 0/1,
  nonnegative byte lengths with UTF8 or Base64 payload, null no bytes.
  No Avro OCF/container, union/schema negotiation or float.
* `file.encode_resp2_value@1.0.0(document:object) -> string`: closed
  {value}, exact int64 RESP integer; tagged {bulk:Base64|null},
  {array:[...]|null}, {simple_base64} or {error_base64}. Exact CRLF
  framing and lengths, simple/error cannot include CR/LF. ≤32 depth
  and ≤4,096 nodes. Preserve null distinctions; this merely produces
  RESP2 bytes, never connects or sends a command.
* `file.encode_sqlite_record_payload@1.0.0(fields:records) -> string`:
  explicit closed rows {serial,kind,value}, serial types 0–9 and
  ≥12, matching exact null/integer widths and constants, finite real
  with exact bits_hex and reduced rational identity, blob Base64 and
  strict UTF8 text with length matching serial. Reject reserved10/11.
  Canonical SQLite header varints and header-length fixed point,
  exact big-endian values, ≤4,096 fields. No database page or SQL I/O.
* `file.decode_postgresql_copy_binary@1.0.0(data:string,columns:int64) -> object`:
  complete PostgreSQL binary COPY signature, zero flags and extension
  length, declared caller columns1–128, every row signed int16 field
  count and per-cell signed int32 byte length (−1 null), exact final
  −1 row marker with no trailing bytes. ≤4,096 rows and ≤65,536 cells.
  Return {columns,rows}, rows arrays of canonical Base64 or null.
  Cells opaque; no DB type inference, PostgreSQL server or command.
* `file.encode_postgresql_copy_binary@1.0.0(rows:array,columns:int64) -> string`:
  inverse exact COPY profile; explicit positive column count1–128,
  every row exact arity, canonical Base64 cells or null, same caps.
  Write header, row framing and final marker to a returned byte value
  only; never contacts PostgreSQL or imports rows.

Editable COPY binary roundtrip without a database:

```loom
loom 1;
formula review_saved_copy;
input rows: array;
input columns: int64;
let data = file.encode_postgresql_copy_binary@1.0.0(rows=$inputs.rows,columns=$inputs.columns);
let decoded = file.decode_postgresql_copy_binary@1.0.0(data=$steps.data,columns=$inputs.columns);
output data=$steps.data;
output decoded=$steps.decoded;
```
