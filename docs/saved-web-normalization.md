# Normalize saved web data for composition

Six pure operations on explicit local authored documents or saved metadata.
No requests, scheduling, file reads, provenance/freshness inference, credential
interpretation, or browser rendering. HTML URLs/text and XML selected text are
intentionally emitted as stored declarations: include them only in an
appropriately scoped workflow.

- `openapi.compile_closed_scalar_body_rule(text,method,path,body)` selects
  exact locally declared operation body (`request` or exact 100–599 selector),
  then exact application/json schema. Converts a strictly closed inline object
  (additionalProperties false) with at most 128 string/boolean/int64/null
  scalar properties, optional required list, to the schema dialect consumed
  by json.validate_structure. Integers require explicit int64 format.
  No unions, nullable keywords, other constraints, references or defaults:
  unsupported schema keywords refuse, not silently weakened. This compiles
  under AtomLoom's int64 JSON domain, not general OpenAPI validation.
- `html.extract_ordered_list_tree(html)` emits one-based preorder ordinals,
  nearest enclosing ordered item or null, and normalized text excluding
  nested list subtrees. Unordered boundaries reset ancestry. It doesn't
  interpret authored numbering overrides, styling, or accessibility.
- `html.project_picture_source_sets(html)` emits one row per saved picture:
  ordered source declarations (srcset/sizes/type/media) and one fallback img
  declaration (src/srcset/sizes), missing attributes null. This does not
  resolve or interpret URL strings/media queries or decode images. Requires
  direct sources before exactly one direct fallback, max 128 pictures,
  32 sources per picture, 4096 bytes per value, 128 KiB aggregate raw values.
  Both HTML transforms use the bounded tolerant parser and 256 KiB source cap;
  ordered items cap 256 rows and 64 KiB raw text.
- `xml.project_relative_leaf_paths(text,parent,columns)` projects a closed
  record per expanded-name parent in preorder. Each column is
  `{output,path}`, relative path made of 1–8 explicit expanded names.
  Missing is null, empty leaf is empty string. Duplicate output names,
  multiple matches at any segment, or nonleaf selected node refuse. Max
  32 columns, 256 records, 65536 child visits, and 256 KiB JSON result.
- `http.resolve_saved_byte_range_request(values,complete_length)` accepts
  one authored bytes=first-last, bytes=first-, or bytes=-suffix over
  a known nonnegative exact int64 length. Gives an exact half-open span
  or unsatisfiable/null endpoints and zero bytes. Clip past the last byte;
  empty representations and suffix zero are unsatisfiable. No multipart,
  range delivery or payload bytes.
- `http.reconcile_saved_cache_age(clock)` accepts exactly sent, received,
  as_of, age (nonnegative int64 seconds), and date (nonnegative int64 or
  null). Report apparent age (null without Date), response delay, resident
  time, corrected initial and current age using widened-by-check arithmetic
  over caller clocks. Null Date contributes no apparent-age floor; chronology
  and overflow refuse. Does not prove freshness, caching or actual timing.

Malformed typed metadata, cap violations or cancellation refuse rather than
returning partial records.
