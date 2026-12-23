# Saved web evidence transforms

These pure operations work on explicitly supplied local data. No requests,
form submission, browser automation, credential capture, or execution. Selected
text/URLs and supplied form values may be private; share only when intended.

- `openapi.bind_saved_form_scalar_inputs`: exact reviewed local operation and
  existing strict inline form-urlencoded declaration profile, then read exact
  scalar values from a saved form body. Unknown, repeated, missing-required or
  noncanonical scalar values refuse. Types are string, true/false and signed
  int64. Existing parser caps apply; nothing is submitted.
- `http.decode_saved_server_timing`: bounded ordered Server-Timing token
  metrics; optional unquoted exact millisecond decimal with ≤3 fractional
  digits maps to integer microseconds; report only description presence.
  Strict token or quoted description parsing, no unknown parameters or
  duplicates within a metric. Repeated metric names remain separate. Max
  16 fields, 4096 bytes, 64 metrics.
- `http.normalize_saved_date_window`: independently optional, single saved
  exact IMF-fixdate Date, Expires and Last-Modified with weekday validation.
  Return exact Unix seconds or null and signed differences relative to Date;
  preserve inversions rather than inferring validity/freshness.
- `html.project_selected_link_records`: for a supported saved selector,
  require every match to be an anchor with nonempty href. Return exact authored
  href and normalized text in match order. No application to live DOM,
  URL resolution or href execution. Existing selector caps plus 2048
  bytes per href, 64 KiB raw selected output.
- `html.project_form_button_labels`: unique exact saved form ID, descendant
  authored BUTTON labels only, excluding nested forms and explicit external
  form reassignments. Return one-based ordinal, normalized text, declared
  type or null, disabled attribute. No button values or computed activation;
  max 128 buttons and 64 KiB label bytes.
- `xml.group_leaf_text_by_qualified_attribute`: select exact expanded-name
  elements and group leaf text by their required literal nonempty expanded-name
  attribute value. Preserve first group order and all occurrences. Missing
  grouping attribute or complex selected element refuses. XML limits plus
  128 groups, 256 samples, 512-byte keys, 8192 bytes/leaf, 64 KiB raw values.

Malformed profiles, hard limits and cancellation refuse without partial results.
