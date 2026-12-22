# Exact GeoJSON Point collections

These passive atoms exchange a bounded location-only subset of GeoJSON with
the same integer microdegrees used by the native polygon filter.

- `geo.decode_points_geojson_e6@1.0.0 {text:string} -> records` accepts a
  FeatureCollection with exactly `type` and `features`. Each ordered
  Feature requires exactly `type`, `id`, `geometry`, and `properties`;
  its Point requires exactly `type` and `coordinates`. Member order in
  these objects is not significant. Each resulting record has exactly
  `{id:string,lon_e6:int64,lat_e6:int64,properties:null|{}}`.
- `geo.encode_points_geojson_e6@1.0.0 {rows:records} -> string` writes those
  exact records as compact ordered Features with deterministic six-place
  coordinate formatting. Null and an empty object remain distinct.
  The empty collection/record array round-trips.

Coordinates must be `[longitude,latitude]`, as numeric JSON integers or
ordinary decimal notation with at most six fractional places. Exponents,
altitude, out-of-range values, non-Point or null geometry, extra members
or data properties are not supported. Values are converted without
rounding, latitude is within ±90 and longitude within ±180 (both inclusive);
decimal spelling, JSON layout and negative zero are not retained. IDs are
case-sensitive strings, 1–128 ASCII bytes, starting with a letter or digit;
subsequent characters can also be `.`, `_`, `:` or `-`. IDs are unique
across all features; numeric IDs are not coerced and leading zeros are
retained. No IDs or coordinates are inferred. Nonempty properties,
duplicate members, extra fields and missing members are refused rather
than silently omitted. The UTF-8 input/output cap is 64 KiB; at most 128
features.

See [RFC 7946 position/Point](https://www.rfc-editor.org/rfc/rfc7946#section-3.1.1)
and [Feature/FeatureCollection](https://www.rfc-editor.org/rfc/rfc7946#section-3.2)
for the encompassing format. This is an intentionally narrower profile,
not a universal GeoJSON reader or an anonymizer. Locations and IDs are
still caller data and may be sensitive. No mapping, geocoding, storage,
link following, or effect is performed. See the
[offline composition example](../examples/geojson-point-collection-filter/).
