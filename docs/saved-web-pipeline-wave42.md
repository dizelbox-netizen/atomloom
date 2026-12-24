# Saved web pipeline profiles

Pure narrow v1 operations over caller-provided saved data. No real network,
external source access, DOM actions, provenance or live-runtime inference.

- api.compare_saved_jsonapi_resource_identities: two strict JSON objects
  <=256 KiB each with primary data arrays <=256 resources; exact unique
  literal (type,id), UTF8 nonempty with bounds128/256 bytes, no controls
  or U+FFFD. Local IDs/errors envelopes refused. Other fields incl included
  ignored. Shared ordinal pairs in before order, unmatched ordinals per
  side. No payload echo, deletion/entity identity claim beyond pair match.
- api.audit_saved_graphql_fragment_type_coverage: two caller-listed
  possible/covered type arrays <=128 each; unique exact ASCII GraphQL
  names <=128 bytes. Covered intersection count and missing/unknown
  ordinals. No query parse, fragment expansion, abstract-type inheritance
  or completeness proof.
- html.project_authored_media_source_profiles: <=128 parsed audio/video
  elements, authored direct src presence, up to64 direct source children
  with src/media/type presence only, order retained. Does not select or
  fetch playback sources; no URLs, text, or values emitted.
- html.project_authored_role_token_inventory: <=128 parsed elements with
  explicit nonempty role <=512 bytes; HTML whitespace-split tokens,
  <=16 unique case-folded ASCII alphanumeric/hyphen tokens <=64 bytes.
  Reports ordinal/tag and literal normalized tokens, not recognition,
  fallback selection or computed accessibility roles.
  Both HTML profiles use bounded 256 KiB parsed DOM with standard pruned
  node categories.
- openapi.project_saved_array_parameter_profiles: supported selected saved
  operation, inline schema declarations, path item then operation override
  by exact name/location (header lowercased). Duplicate at same level
  conflicts. <=128 per level/merged, names nonempty UTF8 <=128 bytes no
  controls/U+FFFD. Only merged array parameters returned, item type one
  of string/integer/number/boolean, supported styles by location and
  literal/default explode. No reference resolution, content evaluation
  or URI/request generation.
- xml.audit_selected_child_attribute_uniqueness: strict bounded XML
  parser, exact expanded names for parent, direct child, and attribute.
  Up to128 matched parents and256 selected children each. Attribute
  value literal UTF8 <=512 bytes without controls/U+FFFD; empty and
  missing differ. Reports duplicate first/duplicate one-based selected
  child pairs and missing ordinals, never values. No global uniqueness
  or raw wire identity inference.
