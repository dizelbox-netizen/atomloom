# Inspect one committed scheduled Worker service snapshot

Use the exact package from the [Studio authoring workflow](../studio-worker-service-package/).
The status command separately validates exact package bytes and pure plans
before reading one committed checksummed snapshot of the explicitly
chosen owner-private directory. It does not initialize, repair, claim,
cancel, recover, execute or acquire the writer lock.

```sh
atomloom watch-worker-service-status atomloom-worker-service.json \
  --expect-package PACKAGE_SHA --state-dir ./private-service
```

The report includes immutable target, schedule attempts/success/failure,
ordered owned admission identities and outcomes, attempts, stored lease
or retry deadline (null when absent), and a successful result's exact
canonical JSON byte count/SHA-256 verified against the pinned Worker
output types. It omits result bodies, inputs, state, configuration,
lease tokens and paths. Retrieve a particular result separately through
the existing `queue-result-pinned` with exact job/plan/task identity.
It can read while the writer owns the Store. Publication may be observed
before the writer acknowledges directory synchronization. It is not a process liveness
check or a lease-expiry classification. Target settled means reached
the absolute schedule target with no outstanding owned job; terminal
errors remain explicit. The package pin identifies the artifact checked
for this read, not historical package provenance.

The actual CLI checker uses an owned ephemeral Studio to prepare a
pure package, starts a disposable foreground service through a separate
explicit command, pauses only its owned process group after observing a
persisted running claim, reads identical status with the writer lock
held, resumes and verifies both exact signed MaxInt64 result receipts.
Missing, stale, foreign, corrupt stores and malformed/wrong packages
refuse without modifying state. No remote worker or external effect.

```sh
python3 check.py /absolute/path/to/atomloom --expected-cli-sha256 SHA256
```
