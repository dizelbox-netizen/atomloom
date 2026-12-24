# Explicit multi-label annotation evidence

Six pure record transforms compare supplied set-valued annotations and predictions over a closed declared vocabulary. They expose row-level label differences, per-label contingency counts, error signatures, cardinality profiles, pair co-occurrence evidence and explicit incompatible-label violations. No model training, network, or assumption that reference labels are correct is involved.

Run the independent synthetic checker against an exact pinned local CLI:

    python3 check.py /absolute/atomloom --expected-cli-sha256 <sha256>

The checker executes actual authored and compiled portable formulas for each atom, comparing full outputs with independently calculated Python set/counter results, including 64-label boundary, empty records/labels and malformed/unknown/duplicate whole-refusal cases.
