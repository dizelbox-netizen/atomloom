# Typed intake from saved sources

These operations only transform explicit local snapshots. No callback,
authentication, networking, external references, or execution. Selected
HTML/XML/path data is literal caller content; share only within its intended
audience.

- `html.project_selected_data_records`: select rows with the existing strict
  bounded selector, project only explicitly named lowercase data-* attributes
  into distinct caller column names. Null means missing and empty remains empty.
  Caps: 16 columns, 128 KiB HTML and 64 KiB aggregate value bytes.
- `xml.project_named_leaf_values`: preorder occurrences of one explicit
  expanded element name with depth (root 0), one-based occurrence and exact
  parsed text. If any selected element is not a leaf, refuse instead of
  flattening it. Caps 256 rows, 8192 bytes/value and 64 KiB value bytes.
- `http.normalize_saved_deprecation_window`: project optional single
  Deprecation structured @-date (canonical signed decimal, at most 15
  digits) and Sunset strict IMF-fixdate against caller as_of. Distinguish
  missing timestamps and return order flag/null and reached flags.
  No automation, notification, or availability inference.
- `http.audit_saved_partial_content_window`: compare one saved partial
  Content-Range with caller-declared complete length, expected half-open
  interval, and counted body length. Distinguishes known total, window
  agreement and both byte-count comparisons. No payload or authenticity.
- `openapi.bind_saved_scalar_path_inputs`: bind one explicit literal
  OpenAPI operation and saved path under existing strict unreserved-segment
  matching rules, then apply only required inline scalar path declarations.
  Path-item declarations overridden by operation; missing/excess,
  duplicate declarations and unsupported keywords refuse. Keep exact string,
  boolean or canonical signed int64, never execute or match arbitrary routes.
- `openapi.project_declared_server_template_variables`: inventory linked
  template placeholders and variable definitions from explicit top-level
  servers; return one-based server ordinal, name, enum count and zero-based
  index of default value (null for unconstrained variable). No hosts, target
  URLs, enum values or defaults emitted, and no URL instantiation.
  Caps 16 servers, 32 variables each, 64 enum choices.

Malformed input, hard caps and cancellation refuse without partial output.
