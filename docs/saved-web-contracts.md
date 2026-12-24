# Saved web contracts

Pure narrow v1 saved-input operations; do not use these results as network,
security or deployment guarantees.

- http.group_saved_vary_key_observations: caller supplies <=32 unique selected
  ASCII header names (no wildcard) and <=256 object observations containing
  only those names. Case-fold names and reject duplicate folded keys.
  Each value is <=16 literal ordered string occurrences, <=1024 bytes each,
  total <=256 KiB, no controls/U+FFFD. Missing differs from empty array
  and array of empty string. Emits observation and first equivalent ordinal
  only. Not HTTP-specific value normalization or cache key inference.
- api.project_saved_graphql_root_types: saved introspection schema fragment
  with queryType required object, nullable/absent mutationType/subscriptionType;
  each present object's name ASCII GraphQL identifier <=128 bytes, optional
  kind OBJECT. Reports role/name in query/mutation/subscription order. Other
  fields ignored. JSON <=256 KiB. No live introspection.
- api.audit_saved_graphql_directive_locations: <=128 closed name/locations
  declarations (unique names and locations, supported GraphQL locations)
  and <=256 closed name/location observations, literal ASCII identifiers
  <=128 bytes. Emits ordinals, declared and location_listed flags; repeated
  uses are retained. No argument, repeatability or effective execution check.
- html.project_authored_integrity_declarations: <=128 script/link nodes
  with authored integrity attribute, up to16 whitespace-separated unique
  sha256/sha384/sha512 canonical padded Base64 digest tokens of exact lengths,
  attribute <=4096 bytes. Count by algorithm and report tag/ordinal only.
  Inline script contents never traversed. Does not fetch or check resource
  bytes or browser integrity/security.
- html.audit_authored_accesskey_collisions: ASCII-HTML-whitespace split
  accesskey lists, <=128 attribute bytes, <=16 unique individual non-whitespace,
  control-free UTF8 rune tokens, folded with simple Unicode lower mapping.
  Up to256 emitted token rows, no token text; first element ordinal and
  shared-with-earlier flag. Duplicate in same element conflicts.
  No keyboard interaction or effective browser conflict claim.
  Both HTML profiles use bounded 256 KiB parser and common pruned subtrees
  (script element itself intentionally examined by integrity profile).
- openapi.project_named_schema_read_write_fields: selected inline object
  component in saved supported OpenAPI JSON <=256 KiB; <=128 property entries
  and unique required names that exist in properties. Exact nonempty UTF8
  property names <=128 bytes without controls/U+FFFD; inline property object,
  optional literal bool readOnly/writeOnly, both true conflict. Reports
  sorted field names and declared flags; does not validate schema or data,
  resolve refs, or enforce access permissions.
