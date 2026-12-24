# Research validation diagnostics

Open formula.loom or formula.json with input.json in Workspace. Inspect the typed rows and the eleven separately editable primitive calls. The sample uses only invented numbers: complete and missing OHLC buckets, candidate extremum orders, overlapping label durations, purged group splits, resampling and exact model-comparison diagnostics. See ../../docs/research-wave121.md for contracts and assumptions.

Source-only independent checker: `python3 check.py --oracle-only`. Native dual-DSL validation is pending; run `python3 check.py /path/to/exact/atomloom` after the approved registration and build. Expected JSON is generated independently, not a recorded native result. No live source, orders, performance or statistical guarantees.
