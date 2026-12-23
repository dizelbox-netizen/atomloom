# A bounded local foreground scheduler and Worker

The schedule returns the same caller-supplied exact signed MaxInt64 input
on each attempted slot; the fixed pure Worker returns that typed value.
The explicit foreground service runs at most two attempted slots in one
dedicated owner-private Store and waits for each exact owned Worker
before a subsequent slot. Both calls use actual stock processes, not
an invented result or external network. See [the command contract](../../docs/scheduled-jobs.md#bounded-foreground-scheduled-worker-service).

Run the native acceptance checker on a supported Unix host with a
reviewed stock binary. It creates only private temporary files, compiles
the Worker document to canonical JSON, and uses separately reviewed plan
pins. It verifies exact pinned results, absolute target replay, wrong
pin/config/target refusal without state changes, and owned-process
interruption/reopen after observing a committed claim. Killing the owned
process group also stops its child; normal SIGTERM cancels the direct
child. The test waits for the real fixed lease deadline on restart.
The independent Go process-exit test proves atomic admission/journal
pre- and post-commit behavior. No daemon, live endpoint or remote Worker
is started, no pruning or external actions performed.

```sh
python3 check.py /absolute/path/to/atomloom --expected-cli-sha256 SHA256
```
