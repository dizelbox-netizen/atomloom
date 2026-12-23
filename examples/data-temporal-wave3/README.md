# Manifest, queue, causal and availability checks

Six pure operations work with supplied synthetic observed records: ordered
manifest audit, point-event dependency delay checks, distinct-source
quorum availability, FIFO hypothetical replay, contiguous budget batches,
and exact cumulative budget audit. Run:
`python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.
The independent checker uses both generated editable text and canonical
JSON DSL forms. No actual queue, booking, or payment actions.
