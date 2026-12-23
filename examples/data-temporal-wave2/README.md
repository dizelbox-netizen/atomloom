# Event and state reconciliation

Six pure operations support arrival watermark, lifecycle ID matching,
distinct-source coverage, group cardinality, grouped total reconciliation
and ordered state-chain audits. Their contracts are in data-quality.md
and time-intervals.md. Run the independent generated-formula oracle
with `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.
It checks deterministic synthetic examples in both text and canonical
JSON DSL, with no source requests or persistent actions.
