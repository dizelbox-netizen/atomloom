# Offline synthesis with two typed inputs

A pair goal declares independent `left` and `right` inputs, one `result`
type, and a list of exact pure operation versions. Search enumerates two
unary arms and exactly one final binary merge. Either arm can be empty.
Merge port assignments are explicit: reversing two same-type ports can
produce a different program. There are no learned constants, side effects,
model calls, general branching or arbitrary program execution.

The search prefers fewer calls and has deterministic ordering. Set
`max_depth` (1–6 total calls including the merge) and `max_candidates`
(1–1,024 search states including partial arms). Each of the training,
validation and holdout sets requires 1–24 exact typed synthetic examples,
with disjoint case IDs, families and full input tuples between splits.
Synthesis receives only training and validation. A passing draft is not
automatically published or promoted.

## Reproduce the bundled fixture

```sh
p=examples/pair-synthesis
d=$(mktemp -d)
go run ./cmd/atomloom synthesize-pair "$p/goal.json" "$p/train.json" "$p/validation.json" --out "$d/pair.json"
# Record the returned sha256 independently before accessing holdout.
pin='<recorded sha256>'
go run ./cmd/atomloom verify-pair "$d/pair.json" "$pin" "$p/holdout.json"
rm -rf "$d"
```

The artifact contains the exact formula structure, ordered merge bindings
and digests of selection metadata, not the fixture payloads. It has a
separate format from a unary chain. Verification checks the supplied pin,
catalog and reconstructed canonical plan before it reads holdout. Original
train or validation cases cannot be scored as independent. The pin records
integrity against known bytes, not the identity of the author.

The example discovers `concat(trim(left), trim(right))` using two independent
text fields. Testing both samples with asymmetric inputs exposes swaps,
missing branches and ignored whitespace. The three small holdout cases
are a reproducible functional test, not a quality estimate on production
data.
