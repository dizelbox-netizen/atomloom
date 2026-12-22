# Recovering a page after two failures

A source outage can consume the last retry needed to reconcile an earlier
write. Size the tick budget for full pages, interrupted attempts, failed
source reads and any further attempts to confirm effects. Requeuing a run
does not refill its budget.

## What a retry can repeat

[The local test](../process/mapped_source_recovery_unix_test.go) starts a run
with four ticks and two pages. A child process commits page one, then exits
inside a single-worker map on page two. The provider has stored receipts
for A and B. The guard has received only A's reply.

| Tick | What happens | Remaining |
| --- | --- | --- |
| 1 | The host saves page one and its cursor. | 3 |
| 2 | The process exits after B commits. Page two stays unfinished. | 2 |
| 3 | At lease expiry, the source returns a temporary error. The host discards the returned page and cursor and waits one minute. | 1 |
| 4 | At the due time, the reopened host reads page two again, checks A and B again, reuses A's receipt and looks up B. | 0 |

If lookup confirms B, C runs once and D returns an item error. The host
saves page two and succeeds. If lookup cannot confirm B, the run enters
`reconciling`. An explicit requeue followed by another tick ends in
`rejected` with `limit` before reading the source or querying B again.
In either case the provider receives one apply call each for A and B.
A terminal rejection leaves earlier provider changes in place.

## Host responsibilities

Keep the same plan, guard identity, durable action ledger and provider
receipt history. Replay the same ordered page for each offset and cursor.
Pin the source to a snapshot if its rows can change. The run hash identifies
the plan and cannot detect changed input at a reused cursor. Parallel workers
can change the order and number of checks. Reconcile uncertain effects with
the provider before starting a replacement run.

Run the [original crash test](../process/mapped_effect_restart_unix_test.go)
and the combined failure test on macOS, Linux or FreeBSD.

```sh
go test -race -count=1 ./process -run '^TestMapped(EffectRestart|SourceRecovery)$'
```
