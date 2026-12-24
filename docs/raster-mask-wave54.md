# Exact raster and mask operations

Pure deterministic atoms for saved document masks, scientific grids, pixel
measurements, map rasters and test fixtures. They do not obtain, generate or
identify images or people, infer objects, perform OCR, or access files, browsers,
networks or external agency. Pixel classification and geometry are exactly
relative to the supplied discrete array and caller-selected settings. Index
coordinates are zero-based `row,col`, rows increasing downward, columns right.

Every grid is a nonempty rectangular array of nonempty rows, up to 64×64
cells. Boolean masks contain actual booleans; integer grids contain actual
signed int64 values, including extrema, not floats or numeric strings.
Integer coordinates are typed int64. All records with fields explicitly
specified below are closed. Invalid types, duplicate candidate offsets, ragged
arrays or bad indices reject the whole operation; explicit size caps reject
without truncation. Operations check cancellation; bounded working arrays
and exact wide decimal/rational outputs avoid machine arithmetic overflow.

## Contracts (all version 1.0.0)

- **`image.binary_mask_morphology`**: `grid:array` Boolean, `offsets:records`
  nonempty 1–81 unique `{dy,dx}` integer offsets, each in [-16,16], including
  (0,0); `operation:string` one of `dilate`, `erode`, `open`, `close`.
  Returns a Boolean grid with the original extent. Dilation at p tests any
  foreground p−offset; erosion tests all foreground p+offset. Opening is
  erosion→dilation and closing is dilation→erosion. Samples outside the
  extent are false at **each** pass (including intermediate results); do not
  assume an infinite-plane closing at image borders. Asymmetric offsets are
  supported, not silently reflected in both directions.
- **`image.fill_enclosed_mask_holes`**: Boolean `grid:array`,
  `background_connectivity:int64` 4 or 8, `max_area:int64` 0–4096.
  A hole is a maximal false connected component not touching the grid edge.
  Background 4-connectivity means complementary foreground 8-connectivity,
  and conversely, if interpreting digital topology. The atom tests only
  background topology, no automatic foreground components/identity.
  Fills holes having area ≤max_area; zero fills none. Result object
  `{grid,holes,filled_cells}`; every enclosed component (including skipped)
  appears in row-major first-cell order with `{row,col,area,filled}`.
- **`image.mask_squared_euclidean_distance_int`**: Boolean `grid:array`.
  Returns object `{distance_squared,nearest}` of the same dimensions:
  exact squared Euclidean distance from each pixel to its nearest true cell,
  and `{row,col}` witness (row-major smallest tie). Both values null at
  each pixel if the mask has no true cell. Orthogonal separable minimization;
  no approximation, no inferred object distance or geodesic metric.
- **`image.otsu_integer_threshold`**: signed int64 `grid:array`. Tests each
  distinct observed value except the maximum as threshold t with low class
  value ≤t and high class value >t. Maximizes
  `n_low * n_high * (mean_low - mean_high)^2`, proportional by constant
  1/n² to the conventional between-class variance. Exact reduced rational
  `between_class_score:{numerator,denominator}` decimal strings; outputs
  `threshold` smallest maximizing observed value, `maximizers` all tied
  observed thresholds ascending, and Boolean `mask` of high-class cells.
  Uniform grid has null threshold, score and mask and empty maximizers.
  Values between observed thresholds describe the same split; only observed
  candidates are returned. No image interpretation or quality guarantee.
- **`image.summed_area_rectangles_int`**: signed int64 `grid:array`,
  `rectangles:records` ≤1024, each closed `{top,left,bottom,right}`, nonempty
  half-open rectangle within extent. Uses exact summed-area tables of values
  and squares for arbitrary repeated rectangle queries. Output records in
  request order `{ordinal,cells,sum,sum_squares}`, ordinal and cells int64;
  sums canonical signed decimal strings (squares nonnegative).
  Empty requests return empty records, duplicates remain distinct observations.
- **`image.label_grid_boundary_adjacency_int`**: signed int64 `grid:array`
  containing caller-supplied labels, including zero/negative. Outputs
  `labels` records `{label,cells,outer_edges}` ascending signed label and
  `adjacencies` records `{left,right,shared_edges}` sorted by numeric label
  pair with left<right. Unit edges between unequal labels counted once;
  diagonal contact is not adjacency. `outer_edges` counts grid perimeter
  edges. Equal labels are aggregated even if disconnected; no relabeling or
  inferred correspondence.
- **`image.trace_binary_mask_boundary_loops`**: Boolean `grid:array`.
  Returns records `{vertices,perimeter,signed_area_twice}`. Every true/false
  or true/outside unit cell boundary is a directed edge with true on the
  right, with outer grid extent treated as false. Vertices are successive
  edge starts `{row,col}` on the corner lattice; last connects to first,
  first not repeated at end. Perimeter is number of unit edges. At diagonal
  corner contact choose right turn, then straight, then left, then reverse
  from all oriented edges (not from unvisited edges). This convention
  separates diagonally touching single cells; loops can touch/revisit a
  lattice vertex, but never repeat an edge or ambiguously truncate.
  Loop starts and order use smallest unused edge by row,col,direction
  E,S,W,N. Signed doubled area shoelace uses col as x,row as y,
  positive for clockwise outer boundaries in image coordinates and negative
  for holes. Sum of signed doubled areas equals twice number of true cells.
  Empty true mask yields no loops. Not a continuous/geographic polygon
  simplification or a connected-region summary.
- **`image.convolve_integer_grid`**: signed int64 `grid:array`, nonempty
  signed int64 `kernel:array` ≤9×9, `anchor_row:int64`, `anchor_col:int64`
  valid within kernel. Same-extent two-dimensional convolution
  `out[y,x] = sum kernel[i,j] * grid[y+anchor_row-i,x+anchor_col-j]`.
  Outside samples zero; arbitrary signed asymmetric kernel; not unflipped
  correlation, full one-dimensional linear convolution, or a scaled filter.
  Exact output array of canonical signed decimal strings, no saturation.
- **`image.thin_binary_mask_zhang_suen`**: Boolean `grid:array`.
  Standard Zhang–Suen two parallel-deletion subiterations, in order, with
  outside false. At each subiteration select from the current mask and delete
  simultaneously, then use new mask for next subiteration. Repeat until a
  whole round deletes none. At most initial true cell count+1 rounds;
  each nonterminal round deletes ≥1. Returns `{grid,deleted_cells,rounds,converged}`
  (rounds includes final stable round, converged true on successful result).
  This is an explicit digital thinning algorithm; not a guarantee of
  preserving every user's chosen topology, object structure, or significance.
- **`image.align_binary_masks_iou_int`**: Boolean `reference:array`,
  `moving:array` (each 1–64 in each dimension, may differ);
  `shifts:records` 1–1024 distinct closed `{dy,dx}` offsets in [-64,64].
  Translates moving true cell positions by (dy,dx) on an unbounded common
  lattice. Counts exact intersection and union of full supports, including
  moving cells beyond reference extent, no clipped-score improvement.
  Maximizes IoU (equivalently intersection because full support sizes fixed);
  returns `{ordinal,dy,dx,intersection,union,iou,tied_ordinals}`,
  lex tie by earliest input ordinal (all maximizers returned in input order);
  IoU reduced rational decimal strings or null if union empty.
  If both masks empty all candidates tie, earliest returned with null IoU.
  No optimization beyond caller-supplied candidate translations, no pixel
  interpolation or inferred real-world match.

The existing `optimization.true_grid_regions` returns four-neighbor
component bounding boxes, counts and perimeter. These new contract families
do not reproduce that component summary. The 2D signed convolution is
distinct from the existing full 1D vector convolution.

See [editable raster mask lab](../examples/raster-mask-wave54/README.md) for
a single connected synthetic example whose threshold output is inspected,
morphologically processed, filled, analyzed for boundaries, distances,
thinning and checked translation; unrelated window sums and edges can run in parallel.
