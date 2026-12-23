# Typed saved document contracts

No operation performs requests, changes policies, opens documents in a
browser, or infers authentic source/deployment state. Explicit projections
of saved XML attributes and HTML header text may contain caller data; don't
select private fields for a public report.

- `openapi.project_declared_request_media(text,method,path)` gives a closed
  request-body declaration receipt: declared, required, sorted lowercase
  concrete media types. No body gives false/false/empty. An explicit body
  needs nonempty content. No references, wildcard ranges, parameters,
  examples, request validation or dispatch.
- `openapi.project_declared_response_media(text,method,path,status_selector)`
  selects the literal status key only (100–599, 1XX–5XX, default); no fallback.
  Returns has_content and sorted lowercase concrete media types. Missing
  status refuses, content absent yields empty. No reference resolution.
  Both media transforms cap 64 content keys and reject case-folded duplicates;
  operation selectors use the existing bounded literal OpenAPI inventory.
- `xml.project_direct_child_attributes(text,parent,child,columns)` projects
  ordered rectangular records for matching direct-child elements. Explicit
  expanded names are `{namespace,local}` and closed column bindings are
  `{name,output}`. Distinguishes absent (null) from authored empty text; no
  implicit search of descendants or namespace declaration projection. Caps:
  1–32 uniquely named/selected columns, 256 records and 128 KiB raw values,
  plus inherited strict XML caps.
- `html.project_table_header_keys(html,index,header_rows)` reuses the bounded
  rectangular span grid. Explicitly select 1–16 leading rows; each position
  must be authored TH, with no owner spanning past the selected section.
  Join nonempty normalized header text from top to bottom with a reserved
  literal ` / ` separator; count a rowspan owner once, reject duplicate final
  keys or a segment containing the separator. Return zero-based column/key
  records. Max 256 KiB HTML, 512-byte segments, 16 KiB total key bytes, and
  inherited span-grid limits. Doesn't infer headers from markup semantics.
- `http.decode_cross_origin_isolation_metadata(coop,coep)` accepts at most
  one field per header (exact known token or absent) and returns normalized
  declarations and whether the narrow pair is same-origin plus require-corp
  or credentialless. No browser or runtime isolation proof.
- `http.decode_referrer_policy_tokens(values)` keeps recognized lowercase
  policy tokens in order, counts unknown valid tokens without echo, and
  returns the last recognized token or null. Refuses empty/malformed entries,
  caps 16 lines/4096 bytes/64 tokens. No referrer values, URL data or implied
  browser policy.

Caps, malformed declarations, and observed cancellation yield no partial
receipt.
