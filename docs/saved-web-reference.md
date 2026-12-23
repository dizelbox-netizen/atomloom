# Saved web reference profiles

All six v1 atoms are pure and use caller-supplied saved input. They do not
send a request, select a service or alternative, evaluate OpenAPI or GraphQL,
navigate a frame, or assume that saved metadata reflects a live system.

- **api.audit_saved_graphql_batch_shape** inspects a positional array of up to
  128 saved envelopes, expected count 0–128, max 256 KiB strict AtomLoom JSON.
  Envelope keys are data (object or null), errors (nonempty array of up to
  64 error objects each with nonempty message <=2048 bytes), and extensions
  (object); require data or errors. Output one-based ordinals, data shape,
  error counts, extension presence and expected/observed count agreement.
  No string/message/body echo, GraphQL execution or response attribution.
- **http.project_saved_alt_svc_metadata** accepts pre-split field values:
  lone clear, or one explicit alternative per item. Exact h2, h3,
  http%2F1.1, quoted host:port or :port, no IPv6/userinfo/escapes; DNS-like
  ASCII labels and canonical 1–65535 port. Optional canonical nonnegative
  int64 ma (default 86400), optional persist=1, no unknown parameters or
  duplicates; 32 items of 1024 bytes max. Redacts host and port; only
  reports whether host was omitted. No routing, port, security or expiry
  decision. Not a general Alt-Svc parser.
- **html.project_authored_iframe_sandbox_profile** returns parsed iframe
  order, authored sandbox presence, allowlisted ASCII sandbox tokens in
  authored order (case-folded, unique), and src/srcdoc presence only.
  256 KiB shared bounded HTML, 128 frames, 512 bytes per sandbox attribute.
  No embedded bytes, source URLs or effective browser settings.
- **xml.project_base_declaration_trails** reports expanded xml:base only,
  preorder element ordinal/depth, declaration kind and closest previous
  ancestor declaration's one-based report ordinal. Empty, relative URI
  references, network-path reference with parsed host, and absolute
  HTTP(S) with parsed host admitted; no fragment, opaque or userinfo.
  256 declarations of at most 2048 bytes under the existing strict XML
  parser. No reference/host echo, resolution or fetching; this is
  structural ancestry even when the new declaration is absolute or empty.
- **openapi.audit_saved_discriminator_mapping** selects one inline named
  component in an OpenAPI 3.1 JSON document (256 KiB) and reports whether a
  discriminator is present, then sorts up to 128 explicit mappings by
  literal key. Targets are plain ASCII component names or literal local
  #/components/schemas/name; no other references, escapes or resolution.
  Reports only ordinal, target form, existence, and self reference.
  No implicit mapping, schema inspection, validation or name echo.
- **http.audit_saved_etag_variants** takes up to 256 closed variant/etag
  observations, one ETag field value using the existing narrow ASCII parser.
  Variant labels are exact nonempty UTF-8 up to 256 bytes without controls
  or U+FFFD. Reports first ordinal per variant, exact tag equality vs that
  first observation (weak flag included), weak flag, and whether the first
  *strong* occurrence of an opaque token was on another named variant.
  Weak observations do not seed strong tokens. That flag is intentionally
  relative to the first occurrence, not a universal conflict detector.
  No token/key echo, payload identity or cache policy proof.
