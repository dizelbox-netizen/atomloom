# Saved workflow shapes

All six v1 atoms are pure; saved inputs are supplied by the caller. No
requests, navigation, permissions, patches, schema evaluation, or form fills
occur. Limits and invalid/ambiguous input refuse the whole result.

- **html.project_authored_autocomplete_sections**: parsed input/select/textarea
  attribute inventory, max 256 KiB HTML and 128 controls, 256 bytes per attribute.
  ASCII case-insensitive narrow grammar: on/off alone, or optional section
  (1–32 alphanumerics), shipping/billing, contact prefix, then allowlisted
  name/address/contact field. Contact prefixes apply only to the contact
  fields. Other tokens, including credentials and payment fields, are outside
  this profile. Section ordinals are first occurrence, no section key or values.
  No fieldset inheritance or computed browser/autofill behavior.
- **html.audit_authored_aria_ownership**: ordered explicit aria-owns references
  and explicit-edge cycle flag on the bounded parsed DOM. 4096 bytes/64 targets
  per attribute, 256 bytes per ID and 256 edges total. Element ordinals include
  implied elements and are one-based; missing targets are null. Matched
  duplicate IDs, duplicate tokens and multiple resolved owners are conflicts.
  No raw IDs or accessible names. Not the effective accessibility tree; no DOM
  parent edges included. Both HTML atoms exclude the shared inert markup-node
  categories (template/script/style/noscript/foreign subtree), not computed CSS
  visibility or the inert attribute.
- **http.audit_saved_preflight_methods_headers**: compares one method and up
  to 128 requested field-name tokens against up to 32 allowed method tokens
  and 128 listed header tokens. Inputs are already split arrays, 128 bytes
  per ASCII token. Methods use case-sensitive equality, headers ASCII folded.
  Duplicate array items conflict after applicable folding. Wildcards are
  excluded, and the report only gives method membership and one-based missing
  header ordinals, not values, origin, credentials, safelists or permission.
- **api.project_saved_json_patch_footprint**: narrow closed RFC 6902 operation
  shapes from at most 256 KiB saved JSON, 128 operations, 2048 bytes and 64
  tokens per RFC 6901 pointer, no path or value echoed. Ordered rows retain
  operation, destination depth, and nullable source/common depths for move
  and copy only. Reject moves into proper descendants. Does not resolve
  pointers, check array index spelling, apply a patch or assert applicability.
  Values are carried only through the engine's strict typed JSON decoder.
- **openapi.project_saved_schema_composition**: selected literal component
  name (ASCII [A-Za-z0-9._-], 1–128 bytes) in at most 256 KiB of the supported
  OpenAPI 3.0/3.1 JSON version dialect. Fixed preorder allOf, anyOf, oneOf,
  not regardless of map order; array order retained. Root parent/branch zero;
  children one-based; up to 64 branches per combinator, 256 nodes, depths
  0–16. Objects and, for 3.1 only, boolean schemas are supported. Nonempty
  ref strings mark presence only, max 2048 bytes, never resolved or emitted.
  Other keywords and object properties are not traversed; no schema semantics
  or validation claim.
- **xml.project_effective_space_policy**: strict existing bounded XML profile,
  parent/preorder ordinals (root parent zero), exact xml:space declarations
  default/preserve and inherited policy (initial default). Invalid xml:space
  refuses, similarly spelled unqualified attributes ignored; max 512 emitted
  nodes, source 1 MiB and existing parser bounds. No text normalization,
  extraction or parser-dependent rendering behavior implied.
