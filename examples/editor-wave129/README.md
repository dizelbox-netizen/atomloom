# Saved editor research lab

Inspect formula.loom (or formula.json) in AtomLoom Studio. Each named step is one real pure atom with explicit typed input and output in input.json and expected.json.

The synthetic document has a non-BMP emoji, Cyrillic and CRLF. The UTF16 positions and byte offsets round-trip without splitting code units; two sequential document updates depend on current text while simultaneous edits preserve the original pinned snapshot. Semantic token vectors round-trip, and a pinned word-index delta is validated in full. A symbol hierarchy and translated/stale diagnostic ranges provide explicit evidence, not language analysis. Saved framed bodies include an exact MaxInt64 ID.

After integration, run the text or JSON formula explicitly with input.json. Edit inputs as needed; if text or token base changes, supply the SHA-256 of the independently chosen exact text or canonical compact integer array. No real server/editor/file access or code execution. Python checker --oracle-only exercises the independent references; the optional second path requires a native CLI and its exact SHA and will compare both DSLs. Native not yet run.
