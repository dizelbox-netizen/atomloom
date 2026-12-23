# Saved web bindings, v1

These pure atoms work on caller-provided material only. Neither a parsed HTML
relationship nor a saved header/operation declaration proves runtime behavior.

HTML uses the bounded parsed DOM (up to 256 KiB; shared parser limits apply).
Traversal excludes script, style, template, noscript, and foreign-namespace
subtrees, but does not compute hidden/inert/disabled state. Global element
ordinals are one-based parsed order and include implied HTML elements.

- **html.project_authored_datalist_bindings**: one row per input with an
  authored list attribute (up to 128), with state datalist, missing, or
  wrong_element. A datalist target yields its element ordinal and structural
  descendant option count (up to 512, nested datalists excluded); unresolved
  targets yield nulls. Duplicate IDs only conflict when referenced. List IDs
  must be nonempty and valid, without Unicode whitespace, controls or U+FFFD.
  No IDs, input values, option values or labels are emitted. Does not infer
  whether an input type or browser supports suggestions.
- **html.project_fieldset_legends**: up to 128 fieldsets in parsed order,
  normalized direct legend text (null absent, empty string if present but
  empty), authored disabled presence, and structural input/select/textarea/
  button count excluding nested fieldsets. A second direct legend conflicts.
  Does not compute fieldset disabled-state inheritance or ownership.
- **html.project_output_dependency_edges**: authored output for tokens in
  parsed/attribute order, using HTML whitespace, up to 64 per output and
  512 total. A target yields ordinal and tag; missing yields nulls. Duplicate
  tokens on one output and duplicate matched IDs conflict. No raw IDs, values
  or inferred computation. Token restrictions match datalist IDs; raw for
  attributes are bounded at 8192 bytes. An output with no tokens emits no edges.
- **html.project_table_caption_records**: up to 128 parsed tables containing
  each table's normalized direct caption (null absent, empty string if present
  but empty) and descendant tr count excluding nested tables. A second direct
  caption conflicts. No grid, cell contents, or accessibility-tree claim.
  Fieldset and table text use the existing 8192-byte per label cap and an
  additional 64 KiB aggregate cap each.

**http.audit_saved_trailer_declarations** compares at most 32 caller-supplied
field-values with at most 128 observed trailer field names, not HTTP bytes.
Declarations are comma lists of ASCII field-name tokens (case-insensitive,
outer SP/HTAB around each member only); up to 2048 bytes per field-value,
128 bytes per name, and 128 total declarations. Duplicate declarations
conflict; repeated observations count. Output counts follow declaration order;
missing and extra ordinals are one-based. Neither field names nor values are
emitted. A conservative framing/authentication/representation deny list is
additional narrowing, not proof of protocol legality, validity or provenance.

**openapi.project_saved_operation_tags** uses the existing bounded saved
OpenAPI JSON operation selector, then returns the selected operation's authored
tag sequence (up to 64) and each exact matching top-level tag declaration's
one-based ordinal (up to 128, null if not declared). Names are literal,
case-sensitive UTF-8 (up to 128 bytes, nonblank, no controls or U+FFFD).
Duplicates conflict within either list. Missing lists are empty; explicit
null/wrong shape is invalid. No tag descriptions, URLs, schema resolution,
access or deployed-system claims.
