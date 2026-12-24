# Offline document transfer consistency

The [saved document transfer Lab](../examples/saved-document-transfer-lab/README.md) shows a practical 32-step composition of existing pure AtomLoom atoms: inert RFC 2397 data URLs, RFC 8187 display labels, GNU sha256sum-style manifests, SHA-256 of decoded bytes, literal record filtering and typed decision logic. It ships one editable text formula, an equivalent portable JSON formula and an exact Studio-import workspace populated with synthetic evidence.

The workflow checks independent supplied expectations and detects duplicate same-name manifest rows without deduplication. Its output is an explainable consistency/review decision, not validation of identity or file safety. It performs no actual transfer, file access or browser action.
