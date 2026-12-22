# Repair incorrect connections in a decision formula

An order can enter the picking queue only when the stock is ready and at
least one unit will remain. The [eight-step formula](../examples/guard-repair/broken.loom.json)
calculates both conditions and combines them. Two downstream steps read the
individual conditions by mistake. A blocked order can reach picking even
when the decision says `review`. A ready order can also consume the last unit.

Run the [offline example](../examples/guard-repair/main.go) from the module root.

```sh
go run ./examples/guard-repair
go run ./examples/guard-repair shift
go test -race -count=1 ./lab ./examples/guard-repair -run '^Test(ActionRepair|StockGuard)'
```

The host names two editable ports, `route.condition` and `decision.condition`.
Lab tries four one-port changes and four two-port changes. Only one candidate
matches every observation. Both ports must read `steps.eligible`. Find the
edits in `search.winner.edits` and the ordinary formula in `search.document`.
The formula uses only the standard catalog. Its paths forbid every effect.

| Synthetic suite | Original exact | Repaired exact | Outcome |
| --- | ---: | ---: | --- |
| [Observed failures and successes](../examples/guard-repair/observed.json) | 2/4 | 4/4 | A single draft for review |
| [Independent examples](../examples/guard-repair/holdout.json) | 1/4 | 4/4 | One reservation and three correct referrals |
| [Changed input contract](../examples/guard-repair/shift.json) | 1/3 | 2/3 | Case 1 fails, no receipt |

The second command starts a separate experiment with a different precommitted
holdout. It finds the same document. Case 1 asks for zero units and requires
review. The formula assumes a positive quantity and misses the stop. Inspect
`verification.status`, `verification.counterexamples` and the candidate
traces. The command can complete successfully with a `not_passed` verdict.
The verifier never retries search on these cases.

## Check the selected formula outside Lab

The [Python integration test](../python/tests/test_guard_repair_integration.py)
runs the example and the stock CLI as separate processes. It freezes the first
candidate and checks that the second experiment selects the same document and
plan. The replay contract allows only operations present in the original
formula. Each expected decision is wrapped in the formula's `result` output.

Run these commands in a subshell at the module root.

```sh
(
  set -eu
  work=$(mktemp -d)
  trap 'rm -rf "$work"' EXIT
  go build -o "$work/atomloom" ./cmd/atomloom
  go build -o "$work/guard-repair" ./examples/guard-repair
  export ATOMLOOM_TEST_BINARY="$work/atomloom"
  export ATOMLOOM_TEST_GUARD_REPAIR="$work/guard-repair"
  PYTHONPATH=python python3 -B -m unittest discover -s python/tests -p test_guard_repair_integration.py -v
)
```

Both SDK clients replay the same seven cases. The test also executes the
standalone formula for each input, checks the incorrect zero-unit reservation
and rejects the original document under the selected plan hash. These checks
demonstrate reproducibility. The test derives pins from local files and does
not establish who approved them.

## Run a review in a host

1. Prepare two disjoint [action suites](action-traces.md). Add a `family`
   label to every case. Include at least two families, a required review
   and an autonomous decision in each suite. Keep case IDs and exact
   inputs unique within a suite. IDs, family names and normalized inputs
   must be disjoint across suites. Use `"paths": [[]]` for a pure decision.
2. Supply a trusted snapshot and `lab.ActionRepairSpec`. Pin the compiled
   incumbent plan hash and the SHA-256 of each suite's exact bytes before
   search. Choose the permitted step IDs and input port names. Set
   `MaxEdits` to 1 or 2.
3. Call `lab.SearchActionRepair(ctx, snapshot, spec, source, history)`.
   Check the original traces, the edits and each trial's zero-based
   counterexamples. Only `review_only` returns an artifact. Retain its
   exact bytes and independently record `report.ArtifactSHA256`.
4. Call `lab.OpenActionRepair(ctx, snapshot, artifact, pin, history)`.
   It repeats the historical search and checks the entire reconstructed
   artifact, including the original, selected document, historical evidence
   digest and data exclusions. Only then release the fresh bytes.
5. Call `review.Verify(ctx, fresh)`. The verifier checks the holdout pin
   and exclusions before replaying the original and the frozen candidate.
   It returns both trace reports, including attempted actions on each case.
   Keep `Receipt` and `ReceiptSHA256` from a passing result. The compact
   receipt binds the artifact, candidate plan and holdout fingerprints to
   exact counts. Its correct count includes required reviews. A failing
   result lists counterexample indices and omits the receipt.

## What the search can change

Lab replaces existing references on the permitted ports. Sources are formula
inputs and prior step results of exactly the same type in the original
compiled order. The order keeps combinations acyclic and excludes some
otherwise valid rewrites. Operation versions, literals, output links,
explicit waits and branch targets stay fixed. On an effectful step only
an `if` block's `when` port can change. A changed upstream calculation can
still affect a request. The [simulated write test](../lab/action_repair_test.go)
checks the actual requests and catches an attempt to record after a stop,
even when the final output is correct. No live adapter runs.

The host gets `healthy` if the incumbent already passes, `no_alternative`
if no compatible source exists, `no_repair` if all trials fail, and
`ambiguous` if multiple shortest repairs pass. Search rejects oversized
requests before running trials. Limits are 16 editable ports, 32 plans
including the incumbent, 256 KiB per formula or suite, 1 MiB of candidate
documents combined, 256 steps and 64 cases per suite. Search and verification
each have a five-second budget. [Typed operation repair](typed-repair.md)
covers substitution of an operation with a different implementation.

Use trusted pure implementations. A digest identifies bytes and cannot
authenticate their author. The host controls evaluator isolation and family
labels. Similar cases with different inputs and labels can still leak
information. The example fixtures are public and synthetic. Success grants
no deployment authority and makes no guarantee beyond the observed cases.
The artifact contains formula literals and hashed identities. Keep sensitive
artifacts and reports private.
