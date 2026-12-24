# Atomic event-to-Worker review example

Two explicit editable pure formulas. The first filters synthetic observation labels and produces a single typed `result` object; the second counts the two input lists. The envelopes and expected results are original fictional records with signed int64 extremes. No actual data source, corpus or network access. Run is not automatically triggered by loading a formula or the event envelope.

Use the reviewed local host API in [event-worker-route.md](../../docs/event-worker-route.md): explicitly compile and pin both plans, arm, signal after authenticating source, then Advance. A committed result plus queue admission is recoverable from one Store. Only after admission may an independent coordinator explicitly claim the exact Worker pin and compute Worker outputs. The explicit CLI profile is documented in [event-worker-route-cli.md](../../docs/event-worker-route-cli.md); the separate exact-pinned Worker command is never started by admission.

`python3 check.py` checks the synthetic fixture independently without native execution. Go lifecycle and separate-process SIGKILL proof source is in `process/event_worker_route*_test.go`; Use the actual native gate to establish current verification.

For the complete owned synthetic CLI sequence (separate process per command), run `python3 check-cli.py /path/to/reviewed/atomloom <exact-binary-sha256>`. It creates and removes only a temporary private store, uses current local wall-clock timestamps, and proves unrelated queue jobs remain untouched. It does not contact any provider or reuse a real user store.
