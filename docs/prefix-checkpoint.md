# Resume a pure formula after process restart

A Go host can use `process.PrefixHost` with a trusted private `atomloom.Store`
to persist a completed prefix of a compiled pure plan. The caller compiles
the exact same plan on restart and supplies it again; the store does not
load arbitrary formulas or accept imported checkpoint data.

1. `Start(ctx, id, plan, input, limits)` validates and freezes the typed
   inputs without invoking atoms, and returns revision 1.
2. `Advance(ctx, id, revision, plan)` advances at most one new top-level
   step, or commits the result for a step-free plan. On the final step it
   commits the final output atomically with the revision.
3. `Status(id)` returns only the run ID, plan digest, revision, counts
   and completion flag. `Result(id)` only reads a committed final output.

A previously committed top-level step does not execute again. A process
that dies before the commit may leave pure work to be repeated; competing
advances can both perform work, but only one can commit a given revision.
A stale revision or a different plan is rejected before dispatch. A
canceled or failed advance does not intentionally move the checkpoint;
consult `Status` after an interrupted commit instead of guessing.

The logical step, output-byte and retry budgets are fixed at start and
consumption from committed steps carries over. All limits are explicit
and positive. The timeout is per advance, not a deadline spanning
restarts. The host journals each completed direct branch of a top-level
`parallel` step. Nested steps, individual map items and the in-run cache
can still be recomputed. Plans with non-pure branches
are rejected. This Go API provides no public listener, worker transport
or exactly-once guarantee for external actions.

### Run nested branches concurrently

Use `host.StartWithWorkers(ctx, id, plan, input, limits, 2)` to let two
branches run at once. The last argument sets a ceiling from 1 to 128
for each advance. A branch can request fewer workers. Nested calls share
the same slots. The host saves this ceiling with the other limits, so a
new process only needs the store, plan, run ID and revision to resume.
The existing `Start` method and old records use one worker.

In the [shipping example](../examples/nested-parallel-restart/), ground
and express quotes both use the same pricing subformula. If the ground
quote was saved before a crash, the next advance only computes the missing
express quote. If both were saved, it joins the two results directly.
Neither partial quote appears in the public status or final output.

The private journal binds each result and its step, byte and retry counts
to the run, committed prefix, step path, branch name and limits. Each save
checks that the prefix is still current. The join clears the journal in
the same transaction that increments the revision. After an interrupted
advance, read the status and resume at the stored revision. The host checks
all saved results and charges their budgets before dispatching any sibling.
Concurrent attempts can still repeat pure work. Keep the store private,
as a checksum alone cannot authenticate an imported record.

Hosts that manage their own transactions can use `Plan.AdvanceCheckpoint`
with a `BranchJournal`. Ordinary `Plan.Execute` retains only whole steps.
The process test `TestPrefixCheckpointCrashBeforeParallelJoin` exits after
one durable branch save and verifies the exact result and counters on restart.

The Unix acceptance test actually terminates a process both after a
committed step and during the next uncommitted step, then reopens the
same local store and compares the final exact int64 value with uninterrupted
execution:

```sh
go test -race ./process -run '^TestPrefixCheckpoint' -count=1
```

## Use the stock CLI with a local store

On supported Unix platforms, four explicit commands expose the same
host against the stock compiler. The expected plan hash must come from
your reviewed plan, not be taken from an arbitrary replacement formula.

```sh
atomloom checkpoint-start flow.json --store ./private-state --id demo \
  --expect-plan EXPECTED_PLAN_SHA256 --input input.json \
  --steps 100 --bytes 65536 --retries 2 --timeout-ms 2000 --workers 2
atomloom checkpoint-advance flow.json --store ./private-state --id demo \
  --expect-plan EXPECTED_PLAN_SHA256 --revision 1
atomloom checkpoint-status --store ./private-state --id demo
atomloom checkpoint-result --store ./private-state --id demo
```

The optional `--workers` flag is accepted only at start and defaults to 1.
The separate `pure-prefix-v1` wire profile retains its single-worker limit.
Use the revision returned by the preceding successful advance. Input and
limits are supplied once; a later advance never reads the input file.
The result command only succeeds once the run is done. Status and result
read a committed snapshot without creating an absent store. Keep the
store private: its record contains the inputs and retained intermediate
values until completion. The pinned identity describes the compiled plan,
not the authorship of the formula or the identity of a publisher.

The formula file can be ordinary JSON, .loom source, or a JSON bundle.
You can start from a text bundle, advance once, remove the original file,
and finish using its portable JSON instead. The caller must still supply
the reviewed plan hash, and changing a nested definition cannot attach
to the saved run. The committed top-level step is reused, not executed
again. These commands do not authorize nested effects.

For a Python-hosted pure continuation over versioned JSON stdin/stdout,
see the separate [opt-in pure prefix profile](pure-prefix-wire.md). The
original pure protocol and generic checkpoint CLI remain separate.
