# AtomLoom product direction

AtomLoom is a typed execution substrate, not a universal agent prompt. Its
business logic should travel as data, with the host owning permissions and
providers. A public Go package must not depend on a particular assistant.
Python uses one CLI call per plan. Keep private integrations outside this
repo.

## From primitives to reusable applications

| Layer | What stays compatible | Available now |
|---|---|---|
| Values and atoms | Typed ports, exact operation version, declared effect | Pure standard atoms plus trusted registration from Go |
| Formulas | Checked DAG, typed control flow, plan hash | Composition of atoms and exact-version formulas |
| Packs | Namespace, version, dependencies, identity | Local atomic installation, collision and cycle detection, compiler snapshots |
| Application runners | Inputs, lifecycle, limits, effect ownership | Local HTTP/HTML/JSON runner, durable pure interval jobs, page and event processing APIs for Go hosts |
| Effect providers | Identity, resource, policy, receipts, idempotency | Opt-in guarded reads and host-supplied writes; no implicit authority |
| SDKs | Whole-plan execution and stable structured errors | Go embedding, CLI, and Python SDK buildable as a local development wheel |

Thousands of catalog entries should come from maintained domain packs, not
aliases generated only to inflate the count. A regression test installs
2,048 synthetic operations to exercise catalog capacity; it does not mean
2,048 useful domain operations ship in the product. A useful operation
should have input and output examples, a version, an effect classification,
and at least one behavioural and one rejection test. A useful pack should
supply two complete workflows that share its operations.

## Release gates and order

1. **Executable packages and interoperability.** Run the sample dashboard,
   API and Python client against the same Go checkout; keep plan IDs stable.
   Pin pack content in a dependency lockfile before introducing imports from
   a repository. Verify hashes and reject version replacement.
2. **Durable application lifecycle.** Host processes and schedules using
   the existing page/event/store contracts. Add one supervisor with an
   explicit ownership boundary, bounded retries and persisted trigger state.
   Test loss of a worker during a run and recovery without replaying a
   confirmed write.
3. **Providers and app deployment.** Separate plan construction and
   dispatch. Add adapters for bounded read-only APIs, simulated effects and
   specific authorized writes. Make network destination and credentials
   host-owned; do not add an arbitrary shell or URL executor to the public
   registry. Keep the bundled HTTP server loopback-only.
4. **Catalog growth.** Start with data and documents, monitoring and event
   filters, test fixtures and approval/reconciliation. Publish installable
   packs with compatibility tests and reproducible manifests. Measure
   compile time, resolution latency and memory for large catalogs rather
   than using a raw entry count as a success metric.
5. **Discovery and synthesis.** Generate plans against explicit typed
   ports, allowed operations and example fixtures. Use train, validation
   and holdout cases from the existing laboratory. Promote only plans that
   pass fresh tests and keep human review for new effects.
6. **Release and only then distribution.** Choose a license, stable version
   policy, dependency provenance, build targets and a migration policy.
   Publish artifacts and register worker endpoints only after explicit
   approval. Keep the standalone product useful without the private host.

Do not read a list of future operations as installed functionality. Policies
and run limits must survive retries, application upgrades and connector
replacement. Real effects require the owner to approve the provider and
its permissions independently of generated code.

## Catalog scaling checks

The native operation count excludes scale-test registrations. A separate
synthetic test registers 5,000 exact versions across names and checks
version lookup, duplicate rejection and deterministic scoped Hub search.
An opt-in benchmark exercises 5,000 and 10,000 exact versions:

```sh
GOMAXPROCS=1 go test ./std -run '^$' -bench '^BenchmarkVersionedRegistryScale$' -benchmem -benchtime=200ms -count=2
```

A local Apple M4 Pro / Go 1.27.2 run observed roughly 14 ms and 23–24 ms
for cold registration at those two sizes. Full catalog enumeration
took about 4 and 8 ms respectively. These are single-machine synthetic
metadata measurements, not throughput guarantees or evidence that
thousands of production atoms exist. Use representative third-party
pack metadata and application workloads before setting release limits.
