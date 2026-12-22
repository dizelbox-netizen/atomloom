# Exact GeoJSON polygon interchange

Two pure operations move a single bounded polygon between GeoJSON text and
the integer microdegrees used by `geo.filter_polygon_e6`. They do not resolve
addresses, read maps, reproject geometry, or access any geographic service.

- `geo.decode_polygon_geojson_e6@1.0.0 {text:string} -> array` accepts an
  object with exactly one `"type":"Polygon"` and one `"coordinates"` member in
  either order. Coordinates contain exactly one ring, with 4–65 positions
  including the repeated closing point. Each position has two JSON numbers
  in **longitude, latitude** order. Use ordinary decimal notation with at
  most six fractional places, or an integer, never exponent notation.
  Conversion to signed integer microdegrees is exact and does not round.
  Equivalent zero/closing values may have different decimal spellings.
  The result consists of 3–64 ordered unclosed `{lon_e6:int64,lat_e6:int64}`
  objects, directly suitable for the native filter.
- `geo.encode_polygon_geojson_e6@1.0.0 {polygon:array} -> string` accepts
  those exact unclosed objects in their existing order. It emits a compact
  JSON Polygon with six decimal places per number and an explicit closure
  repeating the first position. Parsed values and order round-trip exactly;
  arbitrary source whitespace and decimal spelling are not retained.

Both reject clockwise, non-simple, all-collinear, repeated-vertex or
out-of-range rings, exact poles, and longitude spans of 180° or more. There
is no antimeridian handling, holes, altitude, extra members/CRS, Features,
or multipolygon support. Strict UTF-8 input is capped at 32 KiB; output is
bounded by the vertex limit. The existing local point filter is unchanged:
inside and boundary points match without reordering. This is a strict
planar, longitude-first subset, not general or survey-grade GeoJSON.
The strict CCW-only input differs from the liberal reader recommendation in
[RFC 7946 §3.1.6](https://www.rfc-editor.org/rfc/rfc7946#section-3.1.6).
See [coordinates](https://www.rfc-editor.org/rfc/rfc7946#section-3.1.1)
and [CRS](https://www.rfc-editor.org/rfc/rfc7946#section-4).

Run [the independent decimal and boundary fixture](../examples/geojson-polygon-filter/check.py)
against a trusted local binary:

```sh
python3 -I -B examples/geojson-polygon-filter/check.py /absolute/path/to/atomloom
```
