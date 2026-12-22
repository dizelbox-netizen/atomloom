# Portable coordinate checks

Both atoms use signed integer longitude and latitude microdegrees and
reject coordinates outside ±180° longitude and ±90° latitude.

- `geo.great_circle_m_e6` accepts two `{lon_e6,lat_e6}` objects. It
  returns nearest-integer meters on a sphere of radius 6,371,000 m.
  This is an approximate model, not survey-grade distance, road distance
  or distance on a specific ellipsoid.
- `geo.cross_source_pairs_e6` scans records with exactly `id`, `source`,
  `group`, `lon_e6`, and `lat_e6`. A group must contain exactly two
  distinct IDs from different sources to produce a candidate. Their
  independent longitude and latitude differences must be within the
  (inclusive) tolerances; longitude wraps at the antimeridian. More
  than two members makes the entire group ambiguous. Duplicate IDs
  are rejected across the input. The limit is 4,096 records, with a
  bounded output. Matches are sorted candidate pairs, not confirmed
  entity identity or instructions to merge.

[The local fixture](../examples/location-pair-review/) runs both atoms
and refuses to pair an intentionally ambiguous group. No mapping
service, geocoder or external data is needed.
