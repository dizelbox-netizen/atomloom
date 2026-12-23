# Saved developer diagnostics, without execution

Each v1.0.0 operation consumes a UTF-8 string (≤128 KiB, ≤512 rows or
findings). Only aggregate counts, flags and zero-based ordinals are returned.
Input itself may be private. No path access, command, request, artifact
retrieval, code analysis, or external inference takes place.

- `git.audit_saved_unified_hunks`: accepts **already extracted** ordinary
  @@ hunk headers and space/+/- body lines. Counts observed line kinds and
  identifies header ordinal when either declared length disagrees. File
  headers, binary/combined diffs and no-newline markers are outside profile.
  Never applies patches or interprets body lines as code.
- `build.audit_saved_pip_freeze`: audits exact NAME==VERSION lines, folds
  ASCII case and collapses runs of dash/underscore/dot in names. Duplicate
  versions are exact spelling; new spellings under the same normalized name
  are conflicts, not a package resolver or version-equivalence proof. Direct
  sources, comments, markers and editable requirements are unsupported.
- `build.audit_saved_ldd_lines`: reads only supplied Linux mapping lines
  LIB => not found or LIB => /absolute/path (0xADDRESS), with outer blanks.
  Reports missing and repeated names without the name, path or address.
  Loader/vDSO lines and arbitrary command output are outside the profile.
  **Do not run ldd on untrusted executables**; the atom does not do so.
- `api.audit_saved_graphql_envelope`: inspects an integer-only saved JSON
  response object with data and/or nonempty errors and optional extensions.
  Distinguishes no data from null data and counts errors with nonempty
  valid field/index paths. Other per-error fields are not interpreted.
  Not a query processor or a full GraphQL schema validator.
- `build.audit_saved_oci_index`: checks used OCI-shaped index fields, sums
  explicitly declared descriptor sizes with exact signed-int checks and
  reports missing platform or repeated exact OS/architecture/variant.
  SHA-256-shaped descriptor IDs are opaque framing only, not verified;
  no pull, trust, archive extraction, content read or platform selection.
- `logs.audit_saved_statsd`: reads saved basic single-metric packet lines
  and counts c/g/ms/s and sampled counters. Supports a bounded decimal
  subset, positive sample rate at most 1, and opaque set value. No tags,
  datagrams, aggregation/weighting, negative timers or emission.

Malformed input, cancellation or exceeded caps reject without a partial
report. Duplicate declarations are evidence from what was supplied, not
proof that the source tool performed a corresponding action.
