Run `python3 check.py /path/to/atomloom` against a stock CLI containing
[these six optimization primitives](../../docs/exact-optimization.md).
The synthetic oracle checks exhaustive active sets, bounded allocations,
isotonic and k-median partitions, ordered search trees, and repeated
matrix multiplication. Text/JSON DSL outputs must agree byte-for-byte.
No real resource allocation or external data.
