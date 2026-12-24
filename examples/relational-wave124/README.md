# Offline relational planning and lineage

Open formula.loom or formula.json in Workspace with input.json. Eleven transparent primitive calls demonstrate synthetic join structure, exact cardinalities, declared storage/index costs, three-valued predicates and minimal source supports. No actual database or SQL execution.

Run `python3 check.py --oracle-only` for independent finite references. Native verification is pending; after approved registration/build use `python3 check.py /path/to/atomloom` to compare both DSLs and refusals. Expected.json comes from the oracle rather than a recorded native output. Full contracts: ../../docs/relational-wave124.md.
