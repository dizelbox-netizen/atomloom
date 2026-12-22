# Review a trace-derived repair after a layout change

Run the [offline HTML example](../lab/reference_repair_test.go) from the module root.

```sh
go test -race -count=1 ./lab -run '^TestReferenceRepair' -v
```

A page moves its title from `<h1>` to `<h2 data-role="title">`. The old
extractor misses the new title. The candidate reads both layouts and
ignores an unrelated menu heading. The test registers two local fixture
atoms and uses the standard trim atom. It reads no pages from the network.

| Cases | Parent correct | Candidate correct |
| --- | ---: | ---: |
| Regression, including the changed page | 1/2 | 2/2 |
| Two new page families | 1/2 | 2/2 |

## Reproduce the review in a host

1. Run the procedure on synthetic examples and record explicit bindings.
   Compare its actual output with an independent expected result. In this
   example three traces agree and a fourth returns the wrong title.
   Only successful traces vote in [the worklist](trace-motifs.md).
2. Call `FreezeReferenceDraftWithSourceCases` for the parent. Keep its
   bytes and pin the digest separately. Before proposing a repair, use
   `RecordReferenceBreak` on a separate set of pages. Keep the record,
   its trusted digest and the original cases for regression testing.
   The record identifies the affected artifact, the plan and zero-based
   counterexample positions. The host decides how to act on
   `pause_requested`. The library never changes a live deployment.
3. Build a new draft with the same ports and allowed catalog. Pin the
   candidate with `FreezeReferenceDraftWithSourceCases`. Call
   `OpenReferenceRepair` with both artifacts, the candidate digest, the
   break record, its digest and the original regression cases. The review
   checks the case order, IDs, families, normalized inputs, expected
   results and step budgets. It replays both plans, checks that the
   parent reproduces the failure and requires the candidate to pass
   every regression case.
4. Only now open the independent examples and call `review.Verify`.
   The review rejects reused IDs, families and normalized inputs from
   either frozen artifact or the regression suite before either plan runs.
   It returns separate paired counts. Both plans remain drafts.

To resume after a restart, deserialize the break record and repeat steps
3 and 4 with the original pinned artifacts. Keep digests in a trusted
channel. They cannot prove authorship or protect low-entropy data.
Use synthetic fixtures. The host must keep accurate family labels,
isolate fresh data and exclude any rejected observations or other
examples outside the two artifacts and the regression suite. The review
cannot detect semantic duplicates with misleading family labels.
