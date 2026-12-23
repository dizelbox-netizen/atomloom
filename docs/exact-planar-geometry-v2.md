# Further exact planar geometry

Pure Cartesian integer-coordinate operations, not geographic projections
or geodesic distance. Closed {x,y} points, reduced rational coordinates
and quantities as numerator/denominator decimal string objects, widened
integer quantities decimal strings. Malformed input, bounds or cancellation
refuse the full result. Uses the shared exact planar geometry implementation.

- `math.planar_polygon_centroid_int(points)`: 3–256 unique vertices of
  a simple nonzero-area polygon, implicitly closed, either winding.
  Reject repeated vertices, self-touch/intersections and backtracking
  adjacent edges. Output signed_twice_area, exact absolute area and signed
  shoelace centroid (may lie outside concave polygon; no holes).
- `math.planar_rectangle_iou_int(left,right)`: closed rectangles
  {x1,y1,x2,y2}, strictly positive dimensions; intersection_area and
  union_area integer decimal strings, IoU exact ratio. Touching only gives
  zero overlap; no object identity inference.
- `math.planar_triangle_barycentric_int(point,a,b,c)`: noncollinear
  triangle, exact weights in a,b,c order summing to one; inside includes
  boundary when all weights nonnegative. Outside weights may be signed.
- `math.planar_affine_map_int(correspondences,queries)`: exactly three
  closed {source:object,target:object} planar point pairs, source
  noncollinear, 1–64 queries. Unique affine mapping determined by pairs,
  target may collapse, determinant exact; mapped array ordinal and point.
  No fit residuals, projection or generalization claim.
- `math.planar_minimum_area_rectangle_int(points)`: 1–256 points.
  Exact minimum area enclosing oriented rectangle by considering convex
  hull edge directions and projection extents; equal area retains first
  edge in hull order. Output area, edge_ordinals, corners CCW from
  minimum directional projections. Single distinct point returns area
  zero, null edge, four repeated corners; collinear set may return
  repeated corners. Not axis-aligned-only and no geographic units.
- `math.planar_segment_distance_int(a,b,c,d)`: closed segments ab/cd,
  zero length allowed. Output exact squared Euclidean minimum distance
  and left/right nearest points; if intersection, use intersection point
  or first lexicographic overlap endpoint. Otherwise compare endpoint
  projections in order a,b,c,d, first equal candidate retained.
