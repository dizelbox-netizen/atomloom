# Saved web inventory composition

Explicit caller-provided snapshots only; none of these operations makes a
request, runs a crawler, interprets credentials, or proves deployed behavior.
Selected text and location declarations may be private.

- `html.project_jsonld_offer_price_records`: explicit literal Offer nodes
  in saved root objects, arrays or root graph. Return nonnegative exact
  decimal price lexeme and three-uppercase-letter currency label, including
  zero. String price retains scale and leading zeroes. No monetary arithmetic,
  currency validation, price timing, availability or sale inference.
  Caps 256 scanned nodes and 128 offers; ≤32-byte price, ≤9 fractional digits.
- `html.project_scoped_microdata_properties`: one authored ID with itemscope
  and no itemref, up to 32 caller-selected fields. Arrays of authored META
  content, TIME datetime, DATA/METER value, or normalized text from explicit
  permitted text tags. Nested scopes excluded; no contextual relationships or
  URLs. 256 values, 64 KiB raw text. Both HTML profiles cap source at 256 KiB.
- `xml.project_schema_location_declarations`: saved expanded XML attributes
  in the XML Schema instance namespace. Preserve ordered namespace/location
  pairs, noNamespaceSchemaLocation yields null namespace. No validation,
  resolution or import. Max 256 records, 64 KiB raw tokens.
- `http.reconcile_saved_rate_limit_observations`: ordered closed int64
  observed/reset/limit/remaining rows; nonnegative, observed increases and
  reset not before observation. Return used count, reset relation, signed
  remaining delta only when reset unchanged. Max 256 rows; no actual quota.
- `http.compare_saved_content_language_sets`: inherited saved language
  profile; added and removed in respective source orders, retained in
  before-order, and relative retained-order change flag.
- `openapi.compare_declared_request_media_profiles`: for one exact key,
  compare declared concrete media sets and absent-body admission in both
  directions. Request body schemas and deployment are not proved compatible.

Malformed profiles, caps and cancellation refuse without partial output.
