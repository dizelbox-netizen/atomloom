# Saved web ordering profiles

Pure narrow v1 profiles; no requests, browser interaction, remote schema resolution
or provenance claim. JSON documents use strict engine decoding and 256 KiB cap.

- api.audit_saved_graphql_connection_edges checks caller-selected connection
  object's <=256 edge array and pageInfo with explicit start/end cursor
  (null or string), hasNextPage/hasPreviousPage booleans. Unique nonempty
  literal cursor <=512 bytes, valid UTF-8 without controls or U+FFFD.
  Compare endpoints only, including empty edges vs null. No cursor echo,
  chronology or completeness inference; unrelated fields ignored.
- api.project_saved_graphql_type_wrappers examines closed introspection
  kind/name/ofType objects, <=16 LIST/NON_NULL layers, consecutive NON_NULL
  invalid, wrapper names null and terminal ofType null. Terminal kind one
  of SCALAR/OBJECT/INTERFACE/UNION/ENUM/INPUT_OBJECT; terminal name literal
  nonempty UTF-8 <=128 bytes without controls/U+FFFD. No schema resolution.
- http.audit_saved_strong_etag_lengths checks <=256 closed rows variant,
  etag, body_bytes. Existing strict ETag parser; exact nonnegative int64
  lengths, variant nonempty UTF-8 <=256 bytes no controls/U+FFFD. Within
  exact variant and strong opaque tag compare length to first occurrence.
  Weak rows give null comparison; token and variant values are not echoed.
  This is caller-counted length consistency, not byte identity.
- openapi.project_named_array_constraints projects one inline named 3.1
  component with type array, items a one-key scalar kind descriptor (integer,
  string, boolean, number, null, object or array), nonnegative int64
  minItems/maxItems, uniqueItems bool. Defaults 0/null/false, min<=max
  required, unknown fields refused. No schema validation or item evaluation.
- html.project_authored_tabindex_bands reports <=256 elements with authored
  tabindex in parsed preorder incl implied tags. Strict canonical int16
  decimal, negative/zero/positive bands. Shared bounded 256 KiB HTML and
  pruned script/style/template/noscript/foreign subtrees. No calculated
  focusability, browser navigation order, or DOM interaction.
- xml.audit_selected_child_order uses strict bounded XML parser. Parent and
  each expected child choose exact expanded namespace/local names under
  existing query-name profile. <=128 expected children, <=128 matched
  parents, <=128 actual children each. Emits parent preorder ordinal,
  actual child count and one-based missing/extra/different positional
  child ordinals. Text and other descendants are not compared.
