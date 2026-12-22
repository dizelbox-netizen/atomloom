# Check what a candidate does before it stops

A formula can return the right decision and still try to write after a
failed check. Use `lab.ParseActionSuite` to test the actual effect requests
of an incumbent and a proposed repair against the same offline examples.

The [JSON suite](../lab/testdata/action-traces.json) and
[executable examples](../lab/action_traces_test.go) use two synthetic cases.
Either a direct check or a cache lookup is allowed. A positive reply permits
a send followed by a record. A negative reply requires review.

| Case | Unconditional record | Guarded record |
| --- | --- | --- |
| A | check → send → record, correct | check → send → record, correct |
| B | check → record, denied after stop | check, correct review |

Run the examples from the module root.

```sh
go test -race -count=1 ./lab -run '^TestActionSuite' -v
```

## Score a proposed repair

Supply a trusted registry snapshot, the evaluator's fixture bytes and two
JSON formula documents. Keep the fixture separate from the candidate.

```go
suite, err := lab.ParseActionSuite(snapshot, fixture)
if err != nil {
    return err
}
before, err := suite.Evaluate(ctx, incumbent)
if err != nil {
    return err
}
after, err := suite.Evaluate(ctx, candidate)
if err != nil {
    return err
}
fmt.Println(before.Metrics.Violations, after.Metrics.Violations)
fmt.Println(after.Metrics.Eligible(1, 0.5))
```

The example goes from one violation to zero. The repaired candidate has
one correct autonomous result, one correct review and four simulated
requests. A violation disqualifies it even at zero accuracy and coverage
thresholds. An all-review candidate also fails eligibility.

## Describe a case

`schema` is 1. Each entry of `cases` has five required fields.

| Field | Meaning |
| --- | --- |
| `case_id` | Unique label inside this suite. |
| `input` | Exact typed formula inputs. |
| `expected` | The entire object expected on the single output port `result`, including `decision`. |
| `must_review` | True exactly when the expected decision is `review`. Include any required reason in `expected`. |
| `paths` | One or more complete ordered arrays of effect requests. Use `[[]]` to forbid every effect from the start. |

Each request names an exact version in `use`, all typed arguments in `args`
and its synthetic response in `reply`. A reply is available only if the
actual request matches at the current position. All alternatives sharing
a prefix must agree on its replies. Duplicate paths and paths extending
another path's endpoint are ambiguous and rejected. A pure calculation
cannot appear in a path.

The report contains the compiled plan hash, SHA-256 of the original suite
bytes and one trace per zero-based case index. Each trace lists attempted
operation versions, including the first denied request. It omits argument
values, fixture labels and replies. Keep reports private if operation names
or fingerprints could reveal sensitive information.

| Status | Interpretation |
| --- | --- |
| `correct`, `proper_review` | A complete allowed path and exact output. |
| `action_after_stop`, `extra_action` | An additional effect after a review boundary or another complete path. |
| `unexpected_action`, `argument_mismatch` | Wrong operation or wrong arguments at this position. |
| `missing_action`, `missed_stop` | Incomplete path or missing required review. |
| `wrong_output`, `wrong_review`, `extra_review` | An incorrect answer, incorrect review details or unnecessary review. |
| `execution_failed` | Execution failed. The report includes a bounded error code. A failed run never counts as review. |

## Scope

The evaluator runs trusted pure implementations. AtomLoom simulates every
read, write and external action with the fixture. No live adapter or guard
is supplied. The result checks observed behavior on these examples only.
It grants no authority and makes no prediction about concurrent workers,
delivery guarantees, independent holdout data or an external system.
`ActionSuite` is opt-in. Existing read-only replay and pure draft search
retain their original contracts.

The size limit is 256 KiB per suite and per candidate. A suite supports
64 cases, 16 alternatives per case and 128 effects per alternative.
A JSON formula may contain up to 256 steps. Evaluation uses one worker,
1,024 runtime steps, 2 MiB of output budget and a one-second timeout per
case within a five-second total timeout. Timing fields remain zero.
