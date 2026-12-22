# Pivot sparse typed records without filling defaults

`records.pivot_sparse@1.0.0` takes `{rows,keys,column_field,value_field,columns}` and returns records. Declare one to eight distinct source record key fields, a source column-ID field and a source value field. Each column declaration is exactly `{from,name,kind,nullable}`: a nonempty string or exact int64 column ID, a unique non-key output name, one of `string` / `int64` / `bool`, and a Boolean declaring whether explicit null is valid. String and integer identifiers are distinct. Columns or values are never inferred.

Each supplied row identifies one observed cell. Keys must be present and have an exact supported scalar value (string, int64, bool or null). Undeclared column IDs, missing input fields and wrong types are errors. Unselected source metadata is ignored. Repeated cells for the same exact key tuple and column are conflicts, even for identical or null values. Output groups follow the first occurrence of their key tuple. Explicit allowed null remains present; an absent cell is omitted; no row is emitted for a key tuple that was never supplied. Empty input returns an empty array. Dense `records.pivot_fields` retains its separate all-declared-fields contract.

Example: for worksheet rows with `row`, `column` and `value`, map column ID 1 to `amount:int64`, ID 3 to `label:string` and ID 27 to `flag:bool` using `keys:["row"]`. If row 9 has only an explicit empty label, that record contains `row:9` and `label:""` but lacks amount and flag. In telemetry, a nullable column can separately represent an explicit null at an observed key.

Limits: 32 column declarations, 4,096 observed cells, 1,024 output groups, 256-byte names/string key components/column IDs, 1 MiB compact selected cell input tuples and 1 MiB serialized result. The operation does no file or network I/O.

## Inverse for observed rows

`records.unpivot_sparse@1.0.0` takes the same ports and column declarations.
Its input contains wide records with exact declared key and output-name fields;
the result emits one long cell per actually present column, in input row order
then declaration order. It preserves explicit permitted null, false, empty
strings and exact int64 values. Declared columns absent from a wide record are
not emitted. Undeclared fields, missing keys, disallowed values, duplicate
key tuples (even if their observed fields are disjoint), and collisions between
output source fields and key fields are rejected. A wide record with keys but no
observed cells is rejected because a subsequent pivot could not reconstruct it.
An empty input array still returns an empty array.

For accepted wide rows, `pivot_sparse(unpivot_sparse(rows))` reconstructs the
same ordered records within their shared limits. Conversely, unpivoting a
pivoted long source emits only its selected typed coordinates and values in
canonical row/declaration order; it does not restore arbitrary extra source
metadata or interleaving. Unpivot limits are 1,024 wide rows, 4,096 observed
output cells, and 1 MiB each of serialized input rows and long result; other
schema limits are identical to pivot.
