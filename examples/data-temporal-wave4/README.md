# Effective-dated and revision checks

Six pure operations create effective intervals, match whole validity
intervals, align repeated key occurrences, audit snapshot revisions,
classify declared bitemporal cutoff and trace selected ancestry. Contracts
are documented in record-joins.md and data-quality.md. Run the independent
synthetic oracle with
`python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.
Each case runs both generated editable text DSL and canonical JSON DSL.
No external state or database is used.
