# Saved data and replay evidence

Six pure operations consume explicit caller-supplied saved bytes or typed
records. They never replay or execute a request, read credentials, infer
provenance, route, or contact a service. Selected text remains caller data.

- `http.project_saved_har_timings`: narrow integral-millisecond HAR 1.2
  timing profile. Required nonnegative time/send/wait/receive; optional
  unknown phases are null (missing or -1); no timing consistency inference.
  Does not validate arbitrary HAR and rejects noninteger JSON numbers even
  in ignored fields. URLs, payload and headers not emitted. Max 256 KiB
  JSON and 256 entries.
- `http.group_saved_content_type_observations`: each closed observation
  carries one captured strict Content-Type or an explicitly absent empty
  list. Group normalized media type in first-seen order and count absent
  separately. Parameters not emitted. At most 256 rows.
- `openapi.audit_saved_operation_observations`: exact literal declared
  method/path coverage and exact/range/default response-key coverage,
  with ordered status metadata only. Unmatched operations or statuses are
  distinct from malformed declarations. No path-template matching, schema
  checks, actual request routing or deployments. At most 256 observations.
- `api.audit_saved_replay_outcomes`: explicit expected case/status and
  inclusive byte-count range against caller-supplied case/status/body bytes.
  Up to 256 unique cases per side. Report pass/mismatch/missing/unexpected,
  with expected-order per-case status/body flags and null if missing.
  No case keys echoed and no fixture or replay performed.
- `html.project_saved_text_blocks`: bounded saved normalized text of
  headings, paragraph, list item, pre and blockquote nodes in document
  order. Outermost eligible block consumes its subtree, preserving no
  rendered whitespace or visibility semantics. Max 256 rows and 64 KiB
  raw text under the existing saved HTML cap.
- `xml.project_qualified_path_attribute_presence`: exact expanded-name
  root-to-element path and unique caller columns describing expanded-name
  attributes. Return absent/empty/present per selected element in order
  without values. Existing strict XML parser; at most 16 path segments,
  32 columns and 256 matched elements.

Malformed supported profiles, caps and cancellation refuse without partial
records.
