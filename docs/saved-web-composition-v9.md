# Typed saved web composition

Six pure operations use explicit local source or typed metadata. No network,
route discovery, credentials, dispatch, cache behavior, or external API
compatibility is inferred. Table text and path bindings deliberately emit
selected caller data; don't publish private input.

- `openapi.resolve_declared_status_selector(text,method,path,status)` resolves
  exact 100–599 before 1XX–5XX before default in one explicit local reviewed
  OpenAPI operation; unmatched returns null/none. No refs or deployment claim.
  Cap 128 declarations, existing source/operation caps.
- `openapi.bind_declared_path_segments(template,parameters)` and
  `openapi.match_saved_path_segments(template,path)` compose or decompose one
  explicit narrow absolute-path grammar: at most 32 nonempty ASCII unreserved
  segments; parameter placeholders occupy the entire segment and are unique.
  Dot and dot-dot, ports/origins/queries/fragments, encoded octets, slash in a
  value and empty/trailing segments refuse (except root `/`). Bounds 2048
  bytes per path, 256 per segment. Binding requires exact declared keys;
  matching a different valid path returns false and an empty map. Not a
  router, URL canonicalizer, HTTP command or authentication policy.
- `html.project_table_body_records(html,index,skip_rows,columns)` reuses
  the bounded span grid. Emit normalized saved TD text under explicit unique
  caller column keys in row order, skipping given leading rows. Repeat
  the same owner text for a spanned slot. Reject TH in retained rows or
  a retained owner begun before the skip boundary. Max 256 KiB HTML and
  256 KiB marshaled result, plus inherited rectangular-grid caps.
- `xml.project_expanded_tree_index(text)` emits preorder element records
  with one-based ordinal and sibling ordinal, parent ordinal/null and literal
  expanded name namespace/local. No text, attributes, or comments returned.
  Max 256 elements and 128 KiB JSON result, with the strict namespace parser.
- `http.choose_offered_content_coding(values,offers)` evaluates explicit
  saved Accept-Encoding preferences for caller-supplied ordered candidates.
  Strict token and q-only grammar, exact integer thousandths. Explicit
  name wins over wildcard; absent header gives all supplied offers 1000;
  sole blank field gives only identity 1000. With a present list, identity is
  implicitly 1000 unless explicit or excluded by wildcard q=0. Highest
  positive quality wins, ties preserve offer order. Emits selected flag,
  zero-based index or null and quality, never compresses or sends data.
  Max 16 lines, 4096 bytes, 64 distinct values and 64 offers.

Malformed inputs, caps, and cancellation refuse without partial results.
