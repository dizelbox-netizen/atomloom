# Compose fields from saved documents

These pure operations process caller-supplied source bytes. They do not issue
requests, handle authentication, follow links, evaluate scripts, or establish
capture provenance. Projected text, URLs and query input values intentionally
reflect the selected data; review the audience before sharing them.

- `html.project_selected_text_fields(html,fields)` takes max 16 closed
  {name,selector,required} declarations, returns exactly those keys. Zero
  optional matches yield null; zero required or multiple matches refuse.
  Inherits saved strict selector profile; cap 128 KiB source and 64 KiB
  aggregate projected text.
- `html.project_named_meta_fields(html,names)` gathers explicit named direct
  parsed-head META content only. Names are case-insensitive ASCII tokens,
  output keys lowercase; arrays preserve document order and repetitions.
  Missing content null, declared empty distinguishable; unused keys empty.
  Max 64 names, 32 rows/name, 8192 bytes/value and 64 KiB projected text.
- `html.extract_hreflang_alternates(html)` projects direct parsed-head Link
  elements with alternate rel and hreflang. Narrow ASCII language-subtag
  syntax, lowercase opaque language code and authored literal target.
  Uniqueness enforced per normalized code. No BCP 47 registry validation,
  routing, URL resolution/fetch, or default inference. Max 128 links, 2048
  bytes/target, 64 KiB targets across the result. Head HTML profiles cap
  source at 256 KiB.
- `xml.project_scalar_content_runs(text,target)` returns matched expanded
  name occurrences in preorder. Mixed immediate text runs and expanded
  child element markers stay ordered; descendants' text isn't included in
  that parent's output. Comments don't split text runs. The existing bounded parser admits
  structure and namespaces first; directives and processing instructions
  (including XML declarations) are not admitted. Caps 256 KiB input/output, 128
  occurrences, 256 runs/occurrence, 8192 bytes/run.
- `openapi.bind_saved_scalar_query_inputs(text,method,path,query)` projects
  one exact declared operation's unambiguous inline query parameters, with
  operation overrides over path-item defaults. Output only present fields;
  reject missing required, unknown/repeated keys and unsupported schema or
  serialization profile. Type exactly canonical signed int64, true/false, or
  string; no request-body schema, coercion, implicit defaults or execution.
  Inherits existing bounded OpenAPI/query parsers; max 64 declarations/scope.
- `http.audit_saved_if_range_response(condition,current_etag,last_modified,status)`
  assumes caller has separately checked an eligible single satisfiable GET
  Range and supplies one saved condition; compares strong opaque tags or an
  exact IMF-fixdate against {unix:int64|null,strong:bool}. Weak tags and weak
  dates do not match. Observed status must be 200 or 206. Return only basis,
  match, expected status and consistency. No range bytes or validators
  returned; no protocol, freshness, identity or provenance proof.

Malformed shapes, bounds and cancellation refuse with no partial result.
