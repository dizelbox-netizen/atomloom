# Editable finite storage model lab
Synthetic keys, versioned rows, ranges and page/cardinality counts. Eleven visible typed operations model B+ construction and checked seek, LSM visibility and pinned compaction, closure, Bloom build/query, two hash replay structures, merge passes and a finite join work optimum. Actual index/filter outputs feed corresponding query atoms. No real database or files.
After native verification:
```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py --oracle-only
```
Independent oracle-only103 positives and fixture passed; native pending. [Contracts](../../docs/storage-wave99.md).
