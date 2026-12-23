# Exact planar geometry

All operations treat signed int64 coordinates as Cartesian planar units,
not longitude/latitude or Earth distances. Points closed {x,y}. Integer
widened results are decimal strings; exact rational coordinates/distances
are reduced numerator/denominator decimal-string objects. No external
geocoding or spatial provenance. Invalid inputs/caps/cancellation refuse
the whole receipt.

- `math.planar_convex_hull_int(points)`: 0–4096 points. Convex hull by
  exact orientation, deduplicate coordinates retaining earliest ordinal,
  omit intermediate collinear boundary points. Output ordinals in
  counterclockwise order from lexicographically smallest point (not repeated
  at closure), twice_area exact nonnegative decimal. Degenerate hulls
  empty/one point/two endpoints have zero area.
- `math.planar_segment_intersection_int(a,b,c,d)`: four closed points,
  closed segments ab and cd; zero-length segments permitted. Exact
  kind none/point/overlap; point rational {x,y} or null; overlap two rational
  endpoints ordered lexicographically or null. Boundary touching is point.
- `math.planar_closest_pair_int(points)`: 2–1024 points; exact minimum
  squared Euclidean distance over unordered index pairs; ties earliest
  lexicographic (left_ordinal,right_ordinal). Duplicate coordinates allowed.
  distance_squared decimal integer.
- `math.planar_point_segment_distance_int(point,a,b)`: exact nearest
  projection onto closed segment ab, t clamped to [0,1] (zero for
  degenerate segment), rational point and squared Euclidean distance.
- `math.planar_rectangle_union_area_int(rectangles)`: 0–256 closed
  {x1,y1,x2,y2} axis-aligned rectangles, x1<x2 and y1<y2. Exact union
  area as decimal integer, overlapping areas counted once, boundary-only
  contact has zero area. No geographic area inference.
- `math.planar_simplify_polyline_int(points,tolerance_squared)`: 1–1024
  ordered points, nonnegative squared integer tolerance. Exact
  Ramer–Douglas–Peucker profile using distance to finite closed segment,
  split at greatest strictly above tolerance, earliest ordinal tie.
  Output retained ascending input ordinals including endpoints.
  Repeated points and zero-length spans supported; this does not guarantee
  topology preservation, minimum segment count or an inferred shape.
