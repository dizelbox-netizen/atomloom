# Saved declaration transforms

All six operations are pure. They don't fetch documents, render scripts, send
requests, negotiate with services or interpret secrets/credentials. Some
operations intentionally return caller-selected authored metadata; approve its
audience before sharing results, especially an embedded JSON object.

- `html.project_attribute_tokens(html, selector, attribute)` projects only
  class, rel, or part from each supported selector match. Returns ordered
  `{present,tokens}` records: tokens split on HTML whitespace, exact order
  and repetitions preserved; empty and absent differ. Existing selector caps
  plus 64 tokens per row, 256 bytes per token and 64 KiB aggregate token bytes.
- `html.extract_embedded_json_object(html,id)` finds one matching literal
  parsed HTML ID outside foreign/template trees. Refuses duplicate IDs,
  non-script matches, nonexact application/json type or any src attribute.
  Strict object JSON only (duplicate/ambiguous surrogate/non-int64 refusal).
  Exact integer data, not JavaScript or JSON-LD execution. 256 KiB HTML,
  64 KiB script body, 8192 nodes and existing DOM depth limits.
- `http.decode_content_languages(values)` produces ordered lowercase
  language tag spellings: 2–8 ASCII-letter primary subtag and optional
  1–8 ASCII-alphanum subtags, at most 63 total bytes per tag. Reject case
  folded duplicates and empty list members. This is not BCP 47 registry
  validation, private-use handling, or locale negotiation.
- `http.decode_common_preferences(values)` projects a deliberately narrow,
  exact lowercase subset of saved Prefer declarations: respond-async,
  return=minimal or representation, wait unsigned exact int64 seconds.
  Returns fixed respond_async/return/wait_seconds; absence is false/null.
  Duplicate directives, parameters, quoted strings, and extensions refuse.
  Both HTTP list decoders cap 16 lines, 4096 aggregate bytes, and 64 entries.
- `openapi.project_declared_response_statuses(text,method,path)` projects
  sorted status selectors for one exact locally declared operation: 100–599,
  1XX–5XX or default. Reject reference responses; no schema/body, runtime
  compatibility or handler behavior implied. Maximum 128 statuses.
- `openapi.project_declared_parameter_requirements(text,method,path)` projects
  sorted name/location/required rows from bounded OpenAPI JSON. Operation
  declarations override path-item declarations with the same location/name;
  duplicate keys within one scope refuse. Header keys are ASCII lowercase;
  path/query keys literal. Path parameters require explicit true. Only
  direct query/path/header parameters; no references or cookies. Ignores
  descriptions, defaults, schemas, and security, and grants no permission.
  Maximum 128 declarations per scope.

Whole inputs refuse without a partial result when admission, caps, or
cancellation fail.
