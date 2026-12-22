# Query exact weighted empirical ranks

`metrics.weighted_rank_int@1.0.0` takes `{samples:records,queries:array}` and
returns one `{query,below,equal,above,total}` record per exact int64 threshold,
in caller order (including repeated queries). Each sample must be exactly
`{value:int64,weight:int64}` with nonnegative weight. Zero-weight samples
contribute nothing. Duplicate values contribute their summed weight;
no separate tie-breaking policy is inferred.

The three masses report weight for values strictly below, exactly equal, and
strictly above the query. Together they sum to positive `total`, which must
fit signed int64; overflow, zero total or invalid inputs reject the whole
operation. A strict empirical fraction would use `below/total`; a
tie-inclusive fraction would use `(below+equal)/total`. This atom returns the
exact ingredients, never a floating-point value, rounding convention,
percentile estimate or extrapolation. It does not infer cohorts, units or
future behavior.

Sample values and thresholds can cover the entire signed int64 range.
Both boundaries use comparisons, not arithmetic on values. The operation
makes a private sorted copy and searches prefix masses; it does not reorder
caller records. At most 16,384 samples, 4,096 queries and 1 MiB encoded
output. An empty query array emits no rows if the supplied sample mass is valid.
