# Explicit selection and sparse row representations

Seven pure transformations gather by ordinal plan, partition by exact
mask, compress and expand equal record runs, bucket time-tagged rows
by irregular cuts, and convert selected fields into sparse columns and
back. Contracts are in record-joins.md. Run the compact independent
native checker with
`python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.
It uses both generated editable text and canonical JSON DSL forms
against synthetic rows only.
