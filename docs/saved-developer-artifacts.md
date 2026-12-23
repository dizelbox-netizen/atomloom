# Redacted diagnostics for saved developer artifacts

These pure inputs are supplied by the caller. None of these operations runs a
tool, reads a path, verifies a remote artifact, loads a command or contacts a
service. Paths, checksums, commands, labels and metadata are not emitted.
Every list of ordinals uses zero-based source positions. Version is 1.0.0.

- **build.audit_saved_go_sum(text: string)** audits the structure of saved Go
  sum lines. The restricted ASCII module/version profile accepts the ordinary
  Go version forms used by the fixture (including suffixes and distinct
  /go.mod entries) and exactly one canonical padded base64 h1 value per
  line. It counts distinct module/version and go.mod keys and reports
  duplicate contents under the same key or a new conflicting value.
  It does not import modules, validate against their contents, verify sums,
  or communicate with any checksum service.
- **build.audit_saved_compile_commands(text: string)** checks a bounded
  compilation database JSON array. Every entry has explicit directory/file,
  exactly one command or arguments, and optional output. Reports repeated
  exact (directory,file) units and repeated (directory,output) declarations
  without invoking a shell or normalizing paths. Counts argv vs explicit
  command rows through the total and argument-vector counts, and missing
  outputs. A repeated output declaration is not proof of a build conflict.
- **api.audit_saved_grpc_status(rows: records)** audits one record per
  completed or incomplete capture, each with values:array containing saved
  grpc-status field values. Codes 0–16 must be canonical decimal strings.
  Missing/repeated fields are kept out of the ordered 17-bin status counts.
  Repeated identical values are ambiguous too; absence does not infer a
  server result or retry advice. No grpc-message or metadata is accepted.
- **test.audit_saved_tap(text: string)** accepts a narrow flat TAP13 profile:
  explicit first-line version, exactly one start/end plan, numbered
  consecutive ok/not ok, optional description, comments, TODO and SKIP.
  Reports ordinary failures separately from TODO, skipped and TODO passes,
  plus observed versus declared count. A count discrepancy is reportable;
  malformed numbering, YAML diagnostics, nested TAP and bail-out are refused.
  No test names, diagnostics or reasons are output.
- **config.audit_saved_editorconfig(text: string)** audits root declaration,
  section headers and duplicate case-insensitive keys within each header
  occurrence. Root must be a single boolean in the preamble. Whole-line
  comments and LF/CRLF are supported; unknown keys and section globs are
  opaque and values are not interpreted. The same textual header appearing
  again starts a fresh scope; no filesystem or glob precedence inferred.
- **logs.audit_saved_segment_offsets_int(rows: records, length: int64)**
  compares caller-supplied positive byte ranges {offset:int64,size:int64}
  against [0,length). Reports union covered, unobserved bytes, gap count
  and overlap witnesses: sort by (offset,original order), flag each segment
  starting before the furthest covered end, then return flags in original
  row order. Touching is not overlap. Ranges must fit the declared length,
  including at signed 64-bit limits. No segment bytes, decompression,
  truncation assumptions or data-loss claims.

Text is bounded to 128 KiB; up to 512 observations/lines, and 256 argv
entries per compilation command. Excessive or invalid input is rejected
without partial output. Input records may be private even where output
is redacted.
