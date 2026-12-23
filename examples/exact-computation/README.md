# Exact computation oracle

Run `python3 check.py /path/to/atomloom` with an already-built stock CLI
containing [these seven computation atoms](../../docs/exact-computation.md).
The synthetic checker independently enumerates subsets, paths, cuts, forests,
subsequences and segment partitions; it checks returned witness feasibility
and exact objective values, not just output labels. Text and JSON DSL outputs
must agree byte-for-byte. No external effects.
