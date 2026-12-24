# Exact finite 3D CAD and spatial evidence (Wave100)

Eleven bounded pure geometric operations over explicit generic Cartesian
coordinates. These are mathematical geometry results, not manufacturing
tolerances, real-system control or performance claims. A point is a three
signed integer array, each coordinate in [−10^6,10^6]. Outputs involving
coordinates, square distances, exact volume, moments or area are reduced
rational decimal-string ratios (integer when denominator is one). Plane
normal is a nonzero integer triple with the same cap; offset in
[−10^12,10^12] defines dot(normal,p)=offset. No floating point.

| Operation | Exact contract |
| --- | --- |
| `math.spatial_segment_plane_intersection_int` | Closed segment a→b, nonzero normal. Returns kind none, point with parameter t, or segment with exact endpoints/t_min/t_max. Entire coplanar segment returns segment; coincident endpoints on plane return point t=0. |
| `math.spatial_segment_triangle_intersection_int` | Closed segment vs three distinct noncollinear triangle vertices. Off-plane intersection tests barycentrics; coplanar case clips the segment to all three nonnegative barycentric halfspaces. Closed vertices/edges included. Output same shape as segment-plane. |
| `math.spatial_closest_point_triangle_int` | Exact closest point to nondegenerate closed triangle; plane projection when inside, otherwise nearest edge. Output point, distance squared and ordered barycentric weights. Convex nearest point is unique. |
| `math.spatial_closest_segment_pair_int` | Two closed segments; skew, parallel, intersecting and degenerate points allowed. Exact squared distance, closest points, parameters s,t in [0,1]. Tied minima choose lexicographically smallest (s,t), including coincident endpoints. |
| `math.spatial_axis_box_union_volume_int` | 0–12 axis boxes, each closed min/max triple with strict positive width on every axis. Exact union volume by coordinate-compressed elementary cells, counting overlaps once; boundary overlap has volume zero. Empty returns 0. |
| `math.spatial_tetrahedron_uniform_second_moments_int` | Four distinct affinely independent vertices, uniform normalized unit mass. Absolute volume, centroid, raw second moment E[xxᵀ], centroidal covariance and inertia per unit mass trace(C)I−C. No material density supplied or inferred. |
| `math.spatial_tetrahedron_plane_section_int` | Nondegenerate closed tetrahedron intersected by plane. Returns none/point/segment/polygon, exact vertices and area squared. Project along first nonzero normal axis in cyclic coordinate order; polygon CCW in that plane starting at lex smallest projected coordinate; segment endpoints lex sorted. No repeated vertices. Area squared zero for lower dimension. |
| `math.spatial_convex_hull_support_facets_int` | 4–16 distinct points spanning full 3D. Enumerate supporting planes, merge coplanar faces. Return each facet's sorted extreme vertex ordinals (not oriented polygon order) and sorted coplanar input point ordinals, facet order by increasing coplanar mask. Edge/interior points are not extreme. Degenerate full-dimensional refusal. |
| `math.spatial_minimum_enclosing_sphere_int` | 1–12 distinct points; exact center/radius² via exhaustive affinely independent subsets of size ≤4, candidate contains every point. Ties choose smallest numerical support mask with bit i for point i. Support lies on selected sphere; no claim of unique support. |
| `math.spatial_delaunay_tetrahedra_int` | 4–10 distinct points in strict general position: any coplanar four or cospherical five refuses the whole input, even if nonempty candidate sphere. Enumerate 4-subsets with no other point inside circumsphere; sorted vertex ordinals, cells increasing numeric mask. No approximate handling of degeneracy. |
| `math.voxel_exterior_cavity_faces_int` | Positive grid dimensions ≤16 per axis, ≤4096 distinct occupied integer coordinate triples within grid; empty allowed. Six-neighbor empty connectivity, one-cell padded exterior. Return occupied count, exterior/cavity face counts, cavities ordered by lex first cell with cell and bordering-face counts. No diagonal connectivity. |

Exact rational operations have small fixed dimension (at most 3×3
elimination for sphere center), bounded coordinate input and small
enumerations. Volume uses arbitrary precision; all integer cells and
counts bounded. Cancellation at input, outer enumerations and during flood,
with capped 1MiB output, no partial result on refusal.

Independent Python references use exact projected signed areas, cross-product
skew parameters, unit-grid box union for tiny integer fixtures, direct
barycentric quadratic integrals, exhaustive cyclic polygon order, supporting
face extreme-membership tests by triangles/segments, explicit vector
circumcenters via cross product/Cramer's rule, and internal empty-component
voxel accounting. Native dual-DSL checks use reviewed binary pin.

The editable synthetic lab is in `examples/spatial-cad-wave100`; it uses
abstract coordinate points, boxes and voxel cells, not actual hardware.
