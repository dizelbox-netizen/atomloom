# Check a proposed formula before review

A model response is a draft, not authority to run a workflow. The host
supplies the task description, typed input and output ports, and an
allowlist of exact pure atom versions. A proposer receives that contract
and the relevant operation signatures, but not the evaluation cases or
their expected answers.

```sh
go run ./cmd/atomloom check-draft \
  examples/draft-review/contract.json \
  examples/draft-review/proposal.json \
  examples/draft-review/cases.json
```

This command reads three separate local files. The example proposal is
checked-in synthetic test data; the command does not call a model. It
checks that the proposal compiles, exactly fits the typed contract and
uses only approved pure operations. All targets in a branch are
checked even if the particular test cases would not select them. The
bounded evaluator runs the compiled plan on up to 64 host-owned cases and
compares the full typed outputs with expectations. The proposal must fit in
256 KiB, with no more than 256 steps. Execution has up to one second per
case and five seconds overall, with cooperative cancellation.

The result is a `draft` report with a plan hash and case count; it is
not publication, installation, live approval, or proof of correctness
on new data. The hash identifies the compiled plan, not case provenance. A wrong result, a malformed draft or an unauthorized
operation is rejected rather than retried or sent to another tool.
For reuse, keep evaluation data separate and perform fresh independent
checks; see the [typed-chain holdout workflow](typed-chain-lab.md).

A Go host may use `lab.ProposeChecked` with a host-supplied
`lab.Planner`. Choose what the planner can see, and use a provider that
honors context deadlines. Do not put secrets or case data into the
description. The public CLI has no model credentials, network service
or ability to grant additional privileges.

## Replay one pure formula against pinned cases

The [pinned formula replay checker](../examples/pinned-formula-replay/check.py)
exercises `replay-formula CONTRACT FORMULA CASES --expect-plan PLAN_SHA256
--expect-cases CASES_SHA256`. The second pin checks the raw case file, not
only its decoded content. The entire typed suite must pass admission
before any execution. Each case then appears once, in input order, with
its position and outcome but without fixture values or case labels.
Unexpected engine errors return no partial report. A completed report
can still contain wrong answers or data rejections; it does not publish
a formula or authenticate the cases.

## Compare two drafts on the same cases

```sh
p=examples/draft-comparison
atomloom compare-drafts "$p/contract.json" "$p/incumbent.json" "$p/candidate.json" "$p/cases.json"
```

Both formulas must pass the same typed, pure allowlist before either runs.
The report compares their results against the same one to 64 supplied
cases. A regression means only the incumbent matched the expected
result; an improvement means only the candidate matched. Output
disagreements count unequal outputs when both runs succeed. Execution
disagreements count distinct execution outcomes, such as a successful
result versus an overflow. The report contains aggregates, plan hashes
and static top-level step counts, not sample inputs or outputs. Static
steps do not measure execution time or actual resource consumption.
The comparison aborts on cancellation or timeout. Neither draft is
selected, promoted or deployed by this command.

The four synthetic fixtures deliberately include two regressions and
one improvement, so a candidate that improves one case cannot hide
a new failure elsewhere.

Use `compare-drafts --details` with the same four paths for local review.
It adds zero-based case positions, per-side outcomes, bounded error codes
and the names of mismatched output fields, not input values, expected
values, actual values or case IDs. Cases correct on both sides are omitted.
This flag is not combinable with `--measure` and does not apply to frozen
regression records.

Use `compare-drafts --measure` with the same four paths for a
report with both outcome comparison and execution counters. Each
formula runs once per case. Counters sum native calls, logical steps,
cache hits and charged output bytes only over pairs where both
formulas finished. A successful but incorrect result still counts
toward this paired workload and is marked wrong in the comparison.
Failed pairs remain visible in the outcome report, not in the
resource totals. The counters are not timings, money or a promotion rule.
The [cache replay](../examples/cache-candidate-replay) verifies identical
outputs and a reduction from eight to four native calls in four cases.

## Keep failed evaluation evidence

```sh
p=examples/draft-comparison
atomloom record-regression "$p/contract.json" "$p/incumbent.json" "$p/candidate.json" "$p/cases.json" --out current.json
atomloom match-regression current.json older.json
```

The first command evaluates both drafts once and writes a canonical
aggregate to a new file. The suite fingerprint tracks ordered typed
inputs, expected results and step limits, not case names. Raw fixture
values are not archived. Fingerprints are comparison metadata, not
anonymization or evidence that an artifact came from a trusted author.
Use this with synthetic data or trusted local fixtures.

The second command reads two existing archives without running either
formula. It distinguishes an identical prior rejection from stale
evidence (for example, after changing the suite), or no prior rejection.
It does not skip, approve or promote a draft; the operator makes that
decision separately.

## Review a local Worker handoff without starting the job

```sh
atomloom verify-local-handoff goal.json candidate.loom.json oracle.json queue-job.json \
  --review local-review.json --sha256 EXACT_REVIEW_FILE_SHA256
```

The review is a manual local record, not an identity or a signature. Its
schema is 1 and its purpose is `pure-local-worker-handoff`. It binds the
exact bytes of the contract, candidate, oracle and actual Worker job with
`contract_sha256`, `candidate_sha256`, `oracle_sha256` and `job_sha256`,
plus the compiled `plan_sha256`. Supply the expected review-file digest
from the trusted review context, separately from the reviewed files.
The CLI reads only bounded, explicitly selected local regular files.

The verifier checks exact bytes before compile or execution, requires the
candidate and Worker job to contain the same canonical exact-version pure
plan, validates the intended input without running the job, and executes
only independent oracle inputs. A success returns metadata, not job
contents. The result is not proof of correctness on the intended input
and does not authorize, queue or execute the job. A changed file needs a
new review or re-verification before a separate submission decision.

The [local synthetic handoff verifier](../examples/evaluated-worker-handoff/verify.py)
tests this boundary through the actual CLI on a temporary queue.

Paired replay also accepts a `loom bundle 1` source or portable JSON
bundle on either side. The same approved native atom list applies to
the entry and every definition, including inactive branches and unused
definitions. Local definition names cannot override native operations.
Both complete programs compile before either runs. The report still
counts top-level steps separately from runtime cost and never promotes
a candidate by itself.


### Keep the tradeoffs instead of choosing arbitrary weights

`records.pareto_frontier_int@1.0.0` takes up to 512 measured options and
one to eight named int64 objectives, each `min` or `max`. An option is
removed only if another is at least as good in every named objective and
strictly better in at least one. Ties and tradeoffs stay in input order.
A missing or non-int64 measure rejects the calculation. The
[offline example](../examples/candidate-tradeoffs) keeps cheaper versus
more accurate options, but drops one that uses more calls for the same
correctness. The atom does not execute candidates, infer missing scores
or promote a winner.


For more than two formulas, use `benchmark-drafts CONTRACT CASES FORMULA…`
with two to eight distinct ready-for-review documents. All compile
before any is run. Resource counters are comparable only when a plan
completed every case, so incomplete rows have none. Completed wrong
answers still count as failures of accuracy, not missing workload.
The [three-way benchmark](../examples/benchmarked-frontier) composes
the measured report with the open frontier formula.

### Keep regression and fresh comparisons separate

`compare-drafts-split CONTRACT INCUMBENT CANDIDATE REGRESSION FRESH
--expect-incumbent PLAN_SHA256` compares both drafts against each suite
and reports their results separately. Use a previously reviewed incumbent
plan digest, and include a case ID and family on each case. Both suites
must be nonempty and contain at most 64 cases combined. Shared case IDs,
families or exact typed inputs across the suites are refused without a
report. This cannot prove the data was unseen or detect semantic overlap.
The command writes no archive and does not select or promote either draft.

Append `--expect-candidate CANDIDATE_PLAN_SHA256` to require both compiled
plan identities before either executes. To pin all three local evaluation
files as well, append the full suffix `--expect-contract CONTRACT_SHA256
--expect-regression REGRESSION_SHA256 --expect-fresh FRESH_SHA256` after
the candidate pin. Each file is hashed and parsed from the same bounded
read bytes; the formula pins identify compiled plans, not raw source text.
A mismatch refuses the whole comparison before any draft is run. The
report format is unchanged; preserve the reviewed pins separately.

The [calibration slope split checker](../examples/calibration-slope-split/check.py)
shows a real tradeoff on synthetic data: both methods match the two clean
cases, and each alone matches one of the two perturbed cases. It uses
exact agreement with a predeclared slope and makes no recommendation.

### Tune one exact integer literal

The [native tuning receipt checker](../examples/tune-int-literal/check_receipt.py) uses
a pinned incumbent, strict calibration request, and checks a separate known/fresh
split with one expected improvement in each. The older [golden-file checker](../examples/tune-int-literal/check.py) is retained, but its
expected.json is not present in this checkout. Tuning reports a review-only draft
and neither reads the holdout nor writes a candidate to disk.

For a separately pinned calibration exclusion list, append `--receipt` to
`tune-int-literal`. The opt-in response contains a review report and, only
when there is one selected draft, the exact UTF-8 strings `candidate` and
`receipt` and the `receipt_sha256`. Preserve the strings byte-for-byte
when saving them, without adding a newline or reserializing their JSON.
The default tuning response is unchanged.

```sh
atomloom verify-int-literal-tuning RECEIPT INCUMBENT CANDIDATE KNOWN FRESH \
  --expect-receipt TRUSTED_RECEIPT_SHA256
```

Verification checks the independent receipt pin before reading suite files,
binds both exact formula documents, and rejects exact normalized calibration
inputs in either suite even under new labels. The receipt does not certify
a source, keep input digests private, or detect semantic overlap.

### Review sensitivity to a whole family of fixtures

```text
atomloom review-draft-families CONTRACT CASES \
  --candidate FIRST_FORMULA FIRST_REVIEWED_PLAN_SHA256 \
  --candidate SECOND_FORMULA SECOND_REVIEWED_PLAN_SHA256
```

Use 2–4 already reviewed exact pure plans; this does not generate plans or
choose a final winner. `CASES` is a local JSON array of
`{"case_id":"a1","family":"a","input":{...},"expected":{...}}` objects.
It carries 3–8 caller-labeled families and up to 32 total cases. Duplicate
case IDs and identical normalized inputs are refused, even within a family.
All contracts and exact plan pins are preflighted before invoking a plan.
The native API has a five-second total deadline, at most 512 case evaluations,
and 65,536 total configured logical steps across the theoretical worst case
(default 128 per evaluation), in addition to the ordinary draft byte limits.

Each fold scores every pinned plan against the exact typed oracle on only the
other families. A plan with a calibration execution failure is ineligible.
The unique highest correct count selects a plan **for that fold only**, even
if that count is zero. A tie is `ambiguous`; no eligible plan is
`no_selection`. Neither runs the held family in that fold. For an
`evaluated` fold, counts distinguish exact matches, wrong outputs and failed
executions. Cancellation or denial aborts without a partial report. Family
indices are zero-based, assigned on first appearance; neither labels nor case
values are included.

A pooled score can hide sensitivity to a family: if P matches three cases
from A and Q matches one each from B and C, P wins pooled 3–2. But each
calibration split picks a candidate that misses all of its held family. The
folds share calibration cases; this is not an independent fresh suite, does
not detect semantic overlap between differently valued inputs and grants no
permission to promote or deploy a draft.

### Find the rows behind an existing disagreement

Use the [validation witness reduction checker](../examples/reduced-validation-witness/check.py)
to replay two exact reviewed pure formulas on one validation case and remove
unneeded rows from one selected input. Its receipt keeps original row
ordinals and reviewed pins, not inputs or outputs. The result is minimal
only under a single deletion at a time, not globally; neither formula is
selected, repaired, or promoted.
