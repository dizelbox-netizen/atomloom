# Repair one wrong operation from prior examples

A scanner should add one to a counter. The example formula multiplies by one
instead. Both operations accept the same named integer inputs and return the
same type, so compiling the formula cannot reveal this mistake.

[SearchAtomRepair](../lab/atom_repair.go) runs the original plan and tries
changing one operation at a time. It records the step, old and new operation
versions, plan fingerprints, correct results, wrong results and execution
failures. It returns a draft only when the original failed and exactly one
edit passes every historical example. The original stays untouched.

## Run the CLI

```text
repair-atom SPEC VALIDATION FORMULA
  --expect-spec SPEC_SHA256 --expect-file FILE_SHA256
  --expect-incumbent PLAN_SHA256 --out NEW_ARTIFACT
experiment-verify ARTIFACT ARTIFACT_SHA256 HOLDOUT
```

The first command takes three regular local files in the order shown. Supply
the exact SHA-256 fingerprints of the specification and source bytes, plus
the reviewed plan hash. Use lowercase hex. The specification pins the two
datasets, their chronological cutoff, the typed ports and allowed operations.
Search reads only the validation dataset. The holdout stays with the verifier.

Standard output is a JSON object with `schema` set to `1` and a `report`.
Inspect `report.incumbent` and `report.trials` to see which step changed and
how the scores compare. Only `review_only` includes `report.document` (the
editable JSON formula), `report.winner` and `report.artifact_sha256`. In that
case the command also writes a frozen experiment at `--out`. Existing files
are never overwritten. Abstention produces a report without a new artifact.
Invalid requests and stale pins exit with code 1 and a JSON error on stderr.

### Reproduce the full check

From the repository root, build the native CLI and make a faulty copy of
the [scanner formula fixture](../examples/experiment-hypotheses/add-one.loom.json). The
commands below compute pins locally for this synthetic exercise. In a real
review, obtain expected pins from a trusted source.

```sh
set -eu
work=$(mktemp -d)
cli="$work/atomloom"
go build -o "$cli" ./cmd/atomloom
data=examples/experiment-hypotheses
sed 's/integer.add@/integer.multiply@/' "$data/add-one.loom.json" > "$work/wrong.json"
digest() { shasum -a 256 "$1" | cut -d ' ' -f 1; }
file_pin=$(digest "$work/wrong.json")
plan_pin=$("$cli" validate "$work/wrong.json" | python3 -c 'import json,sys; print(json.load(sys.stdin)["hash"])')
for kind in pass shift
do
  spec="$data/spec-$kind.json"
  artifact="$work/frozen-$kind.json"
  report="$work/report-$kind.json"
  "$cli" repair-atom "$spec" "$data/validation.json" "$work/wrong.json" \
    --expect-spec "$(digest "$spec")" --expect-file "$file_pin" \
    --expect-incumbent "$plan_pin" --out "$artifact" > "$report"
  pin=$(python3 -c 'import json,sys; print(json.load(sys.stdin)["report"]["artifact_sha256"])' < "$report")
  python3 -c 'import json,sys; print(json.dumps(json.load(sys.stdin)["report"]["document"], indent=2))' \
    < "$report" > "$work/draft-$kind.json"
  "$cli" experiment-verify "$artifact" "$pin" "$data/holdout-$kind.json"
done
printf '%s\n' '{"n":10}' > "$work/input.json"
"$cli" run "$work/draft-pass.json" --input "$work/input.json"
go test ./cmd/atomloom ./lab -run '^Test(RepairAtom|SearchAtomRepair)' -count=1 -v
```

Both experiments suggest changing multiplication to addition and match all
three historical cases. The first holdout passes 3/3. When the required
behavior changes, the second holdout matches only 1/3 and reports
`not_passed`. Check the status field even when the verifier exits normally.
The final manual run returns `{"result":11}`.

The verifier only evaluates the frozen formula. An edited draft needs its
own review and tests. Nothing here deploys or activates a formula. To start
from text DSL, obtain the plan hash by running `compile-text` and then
`validate` on the compiled JSON. Pin the original DSL bytes for
`--expect-file` when supplying that source to `repair-atom`.

The standalone Go example is not present in this checkout. The
[multi-step Go API test](../lab/atom_repair_test.go) uses the embedded host
API to produce and verify an artifact and computes quantity × unit price + fee. It distinguishes a wrong total from integer
overflow, fixes the subtotal and leaves the fee calculation unchanged.

## Use the Go API

Supply an independently reviewed plan fingerprint, a flat JSON or text
formula, and an [experiment specification](../examples/experiment-hypotheses/spec-pass.json) and [chronological validation](../examples/experiment-hypotheses/validation.json) / [holdout](../examples/experiment-hypotheses/holdout-pass.json) split.
Keep a trusted copy of the resulting artifact fingerprint before releasing
the held-out cases to the verifier. Computing a checksum beside a file, as
in the local demonstration above, does not authenticate that file.

```go
report, artifact, err := lab.SearchAtomRepair(ctx, snapshot, spec, source, planPin, history)
if err != nil {
    return err
}
if report.Status == "review_only" {
    // Review report.Document and record report.ArtifactSHA256 independently.
    // Supply the reviewed pin and artifact to lab.OpenExperiment, then call Verify.
}
```

| Status | Meaning |
| --- | --- |
| `healthy` | The original matched every historical case. |
| `no_alternative` | The original failed and no allowed substitution matched its ports. |
| `no_repair` | Each substitution missed at least one case. |
| `ambiguous` | Several edits fit the history. Supply examples that distinguish them. |
| `review_only` | One substitution matched every case. Review and verify it before use. |

The search considers only explicitly allowed pure operations with identical
input names, input types and output type. It leaves literals, connections,
output mappings and control operators intact. Steps with a control operator
cannot be replaced. Bundles are rejected. All candidates, including the
original, must fit the experiment budget of eight plans and one MiB combined.
An excessive search returns a limit error before evaluation. Reduce the
allowlist to narrow the search.

This check needs a compilable original, trusted pure implementations and
expected outputs supplied by the evaluator. It cannot infer missing
requirements or prove correctness beyond those examples. Review artifacts
include the selected formula and contract, which can contain sensitive
literal values or descriptions. Use synthetic data for shared examples.
