# Organize record payloads

Six pure operations materialize an explicit ordinal alignment, factor
shared fields, select deterministic top rows per group, interleave
batches, merge sorted runs, and nest children with explicit orphans.
Contracts are in record-joins.md. Run the compact independent oracle:
`python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.
It executes generated editable text and canonical JSON DSL against
synthetic rows only, with no service access or persistent writes.
