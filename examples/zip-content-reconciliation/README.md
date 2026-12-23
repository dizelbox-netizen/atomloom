# Compare actual ZIP member contents without extraction

Two saved fictional ZIP archives represent two builds of an exported report
bundle. The formula verifies all supported members with a bounded streaming
hash operation and compares the resulting path-keyed manifests. A separate
metadata-only comparison illustrates the difference. No archive path is
opened on disk, nothing is extracted or executed, and no file is written.

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input.json
```

Both inputs (`before:string`, `after:string`) are canonical padded Base64 of
ZIP bytes, not file paths. Both formula representations call the same four
operations: two `archive.zip_content_manifest@1.0.0`, one
`records.snapshot_diff@1.0.0` keyed by literal member path, and one
`archive.zip_metadata_changes@1.0.0`. Outputs are before/after manifests,
actual content changes, and a separate declared-metadata comparison.

Each manifest row contains `path:string`, `kind:string` (file or directory),
`bytes:int64` (verified uncompressed byte count for files), and
`sha256:string|null` (lowercase raw-byte SHA-256 for regular files;
null for a supported empty directory). Rows are in exact path order. For
directories the compatibility profile accepts only a Store member with
zero declared compressed/uncompressed bytes and CRC32 zero.

The atom reuses the strict ZIP reader: canonical padded Base64, canonical
relative UTF-8 paths, no duplicate names, and no members declared encrypted,
links or unsupported in the central directory. Only regular Store or Deflate
entries and the strict empty directory profile in that logical view are
accepted. Bounds: 1 MiB decoded archive, 1,024 members, 256 KiB
uncompressed per file, 4 MiB cumulative uncompressed file content, 512 KiB
serialized manifest. The declared total is checked before decompression,
then actual bytes are streamed under the remaining limits, checked against
declared size and CRC32 (even zero CRC/size), and hashed. Corrupt selected
bytes, malformed input within this reader profile, unsupported central-
directory entries or oversized archives
reject the entire manifest; there is no partial result.

Go's archive/zip central-directory view is authoritative. This does not
compare duplicated local-header metadata with the central directory or
validate unreferenced/trailing bytes. The shared ZIP reader checks local
record existence and bounds, but a contradictory local name, flags, method
or size is not a contradiction of the returned logical member hash itself.
Do not use this manifest as evidence that another ZIP extractor will agree
or unpack the archive safely.

The synthetic `changed.bin` pair has different bytes but the same length
and CRC32. The existing metadata-only diff misses that file, while the
content manifest correctly identifies it. An added and removed file appear
in both comparisons. A separately repacked archive preserves the exact
member bytes while changing order and compression; the logical content
comparison returns no changes.

```sh
python3 check.py /absolute/path/to/atomloom --expected-cli-sha256 CLI_SHA256
```

The acceptance harness checks both textual and JSON formulas, compares
independent Python-generated expected hashes and diffs, and rejects
corruption that metadata listing can still describe. This is a logical
content manifest for the supported bounded ZIP profile, not archive-file
byte identity, complete ZIP metadata or signature verification, evidence of
provenance, a malware scan, or authorization to extract files.
