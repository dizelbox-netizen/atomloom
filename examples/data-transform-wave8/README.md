# Reversible row layout and keys

Six pure transformations support simultaneous renames, packing/unpacking
extra fields, raw complete row windows, and canonical typed compound key
encoding/decoding. Contracts are in record-joins.md. Run the independent
synthetic oracle in both generated text and canonical JSON DSL:
`python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.
No external data or persistent actions.
