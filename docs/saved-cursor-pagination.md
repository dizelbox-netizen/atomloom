# Audit saved cursor pagination

`records.audit_cursor_walk@1.0.0(pages: records) -> object` checks how far one initial cursor walk can be reconstructed from independently saved page metadata. First extract the requested cursor and returned next cursor explicitly, for example from recorded request metadata and a JSON response field. Those observations, not the original HTTP bodies or URLs, are the input.

Each row has exactly `cursor` and `next_cursor`. Explicit null in `cursor` marks the initial request; explicit null in `next_cursor` marks a reported terminal response. Missing fields or empty strings are invalid, not inferred end-of-pagination signals. Nonempty strings are opaque, case-sensitive, and never trimmed, decoded or normalized (non-control whitespace, including a space-only token, remains significant); Unicode controls and U+FFFD are refused. Duplicate observed cursors, including two initial rows or repeats with identical next cursors, conflict even when detached from the initial walk.

The exact fields are:
- `state`: `terminal`, `missing_initial`, `missing_successor`, or `cycle` for the initial walk only;
- `page_count`, total observed rows;
- `walk_ordinals`, zero-based original row positions in followed order, with no repeated position;
- `unvisited_ordinals`, original row positions not reached, in increasing order, and `unvisited_count`;
- `revisit_ordinal`, original position the next edge would revisit on a cycle, otherwise null.

Empty input reports missing initial with no ordinals. A detached loop remains unvisited rather than being called a cycle of the initial walk. A reported terminal page can coexist with unvisited observations. No cursor values are returned. Bounds: 256 rows and 512 UTF-8 bytes per non-null token. Invalid rows, duplicate identities, bounds or cancellation return no partial result.

This primitive neither fetches pages nor manufactures cursors. A terminal walk is a consistency result over supplied metadata, not proof of complete data, server chronology, provenance or authorization.
