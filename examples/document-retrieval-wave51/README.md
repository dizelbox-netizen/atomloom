# Document retrieval and ranking research, Wave 51 (source draft)

The editable Text DSL and equivalent portable JSON formula consume a
small synthetic tokenized corpus. The positional index is built once and
fed into actual phrase, ordered/unordered proximity, and explicit-IDF BM25
score atoms. Document comparison uses the same corpus; the separately
supplied ranked lists and relevance labels exercise RRF and ranking
metrics. No internet fetch, semantic relevance predictor, or live
document source is part of this example.

After a native CLI containing the new atoms passes its build gate:

```sh
atomloom run-text formula.loom --input input.json
atomloom run formula.json --input input.json
python3 -B check.py /absolute/path/to/atomloom
```

The independent oracle compares both DSLs byte-for-byte for generated
corpora; exhaustively enumerates small ordered/unordered windows and
shared passages; computes exact fractions independently; checks
unjudged average-precision bounds from all binary completions of small
rank patterns; and refuses invalid positional partitions, caps, wrong
label types and other malformed data. Input permutations test canonical
results without changing the order of tokens or ranked documents.

See the [contracts and interpretation limits](../../docs/document-retrieval-wave51.md).
