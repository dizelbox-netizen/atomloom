# Saved web closures

Six v1 profiles for caller-supplied saved observations only. The report does
not contact a site or browser, fetch resources, resolve schema references, or
establish provenance, authorization, or conformance beyond the checks below.

- **api.audit_saved_jsonapi_relationships** indexes primary data
  (single resource, array, or null) then included resources by exact (type,id).
  Duplicate resources or repeated linkage in one relationship conflict.
  Relationship names are examined in ascending literal byte order; array
  linkage retains declared order. Edges give one-based source, relationship,
  link and target ordinals; absent targets are null, and relationships without
  data are counted separately. Identifiers, names and values are not echoed.
  Up to 256 KiB of strict AtomLoom JSON, 128 primary and 128 included
  resources, 32 relationships per resource, 128 links each, 512 edges,
  lengths <=128 for type/name and <=256 for ID; nonempty literal UTF-8
  without controls/U+FFFD. Local IDs and errors envelopes are outside the
  profile. Unrelated keys are not interpreted. No full-linkage or validity
  assertion: a missing target can be normal in saved sparse data.
- **http.compare_saved_early_hint_preloads** compares already-decoded hint and
  final preload declarations as closed (target,relation,as) tuples. No Link
  parsing or URL normalization; target is a literal nonempty UTF-8 token
  without whitespace/control/U+FFFD, up to 2048 bytes. Exact preload or
  modulepreload and allowed lower-case as token or empty. At most 128 per
  side; duplicates per side conflict. Matched pairs and unmatched ordinals
  reveal neither targets nor contents. Does not establish resource identity,
  network request, 103 ordering, caching or eventual execution.
- **openapi.project_saved_dependent_required_edges** projects the selected
  inline OpenAPI 3.1 component schema's top-level dependentRequired.
  Property sort is ascending byte order; dependency-array order is kept.
  Caps: 256 KiB JSON, 64 conditions, 64 dependencies each, 256 edges; names
  nonempty valid UTF-8 with no control/U+FFFD, <=128 bytes. Duplicate
  dependencies conflict. No local or remote ref resolution, nesting,
  schema evaluation or inferred policy. Empty lists yield no edges.
- **html.project_control_form_owners** inventories parsed input, button,
  textarea, select, fieldset and output elements. Explicit form ID wins:
  unresolved/non-form targets never fall back to an ancestor. Otherwise
  nearest parsed form is used. Global one-based DOM ordinals include implied
  tags. Duplicate referenced IDs conflict; no raw ID/control values.
  Up to 256 controls, ID up to 256 bytes; blank/whitespace/control/U+FFFD
  IDs refused. Not the form owner after script mutation; no submission.
- **html.project_authored_shadow_slot_inventory** requires one literal host
  ID (up to 256 bytes) and one direct template with exact shadowrootmode open
  or closed. Inventories up to 64 parsed slots in template order and up to
  256 direct light element children (templates/text nodes not counted).
  Strict distinct slot names up to 128 bytes or empty default; no raw names.
  Reports literal matches and presence of authored fallback elements or
  non-whitespace text, not browser slot assignment or fallback rendering.
  Both HTML profiles use the shared 256 KiB parsed-document limit and prune
  script, style, template, noscript and foreign subtrees in ordinary walks;
  the selected template is deliberately traversed as a root for slot metadata.
- **xml.audit_xsi_nil_content** uses strict bounded XML, matching expanded
  namespace, independent of literal prefix. For each xsi:nil, accept true/1,
  false/0 with surrounding XML whitespace. Report preorder element ordinal,
  literal flag, direct character presence (including whitespace), and direct
  element child count. Nil plus either kind of content is inconsistent under
  this narrow rule; no schema nillability check. Up to 256 such rows and
  existing XML parser limits. No element names or values echoed.
