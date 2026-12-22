# Exact literal tag overlap ranking

`records.rank_tag_overlap@1.0.0 {rows:records,query:array,limit:int64}
-> records` is a deterministic local relevance ranking. Each candidate
is exactly `{id:string,tags:array}`, where IDs are unique and both IDs
and tags are nonempty UTF-8 strings up to 128 bytes. The query is
nonempty. Candidate tag arrays may be empty. All tokens are compared
literally, without case folding, whitespace trimming, semantic
inference, normalization, or coercion. Duplicated tags on either side
are set duplicates and do not change the score.

Rows with no shared tags are excluded. Rank by `shared / union`
descending, comparing exact integer cross-products, without floats.
Equal ratios preserve input order even if the underlying counts
differ. The result is capped by the requested limit and contains only
`{id:string,shared:int64,union:int64}`. The result gives candidates,
not an automatic selection, identity proof or authorization. No
inputs are mutated and no catalog, provider or disk is accessed.

Caps: 4,096 candidate rows, 64 literal entries in each tag array
and in the query (duplicates count toward this cap), 1 MiB combined
JSON-encoded input row and query arrays, and requested limit 1–256.
All rows are validated before a result, including ones that cannot
rank or fall beyond the requested limit. Duplicate IDs are a
conflict rather than being merged. The [native example](../examples/catalog-tag-overlap/)
checks the results independently using Python's exact Fractions.
