# Research decisions and acceptance gates

These comparisons inform the design; they do not certify equivalent
functionality. Each direction must pass its own local acceptance test.

## Synthesis and procedural memory

| Primary source | Decision for AtomLoom | Evidence required |
|---|---|---|
| [DreamCoder](https://arxiv.org/abs/2006.08381) | Separate enumerative search from mining reusable abstractions. | Promote only a versioned fragment that compresses multiple independent plans and passes new regression cases. |
| [Microsoft PROSE witness functions](https://www.microsoft.com/en-us/research/project/prose-framework/backpropagation/) | Start with backward type reachability; later add explicit optional inverse constraints for pure atoms. | Every witness suggestion is verified by actual forward execution. Type compatibility does not imply correct results. |
| [AFlow](https://proceedings.iclr.cc/paper_files/paper/2025/hash/5492ecbce4439401798dcd2c90be94cd-Abstract-Conference.html) | Search over bounded typed plan rewrites, with reproducible lineage; compare alternative search policies with the same budget. | Compare correctness and coverage before latency or cost. Save both winning and failing variants. |
| [SkillWeaver](https://arxiv.org/abs/2504.07079) and [SKILL-DISCO](https://aclanthology.org/2026.findings-emnlp.2260/) | Extract versioned interfaces and parameterized verified control-flow fragments, not raw traces. | Rehearse in isolation across workflow families; never count unobserved branches as checked. |
| [TraceCompiler](https://arxiv.org/abs/2608.02680) and [ReTrace](https://arxiv.org/abs/2611.14492) | Infer data dependencies from structured field provenance and connect rules to observations. Keep missing guards and ambiguous arguments in review. | Freeze before evaluation and check actual postconditions, not only completion flags. Related workflows in published evaluations do not prove general reliability. |
| [TypeAgent dispatcher architecture](https://microsoft.github.io/TypeAgent/content/architecture/dispatcher/) | Convert text to a schema-bound action description; validate and dispatch separately. | Unknown or unrepresentable inputs abstain. A valid schema cannot grant permissions. |

The local Lab now exercises three separate layers:

- [Backward search smoke checker](../examples/backward-expression/smoke.py) constructs
  a bounded tree from a requested type, reviewed catalog entries, and
  hand-authored outcomes. Exact plan pins and independently held-out
  cases test the selected tree rather than imply general correctness.
- [Procedural replay](trace-motifs.md#learn-from-operations-actually-executed-by-the-installed-sdk)
  records symbolic data dependencies from operations that actually ran.
  It excludes a well-typed wrong outcome and a variant below the minimum
  support before selecting an explicitly reviewed draft.
- [Pinned handoff verifier](../examples/evaluated-worker-handoff/verify.py) exercises
  selection and activation as separate local steps. A valid draft or matching
  receipt never grants permission or promotes the plan by itself.

For replay with more than one source, the
[two-history agreement formula](../examples/cutoff-source-agreement/flow.loom)
runs the availability and freshness checks on each history before comparing
them. The example shows how a late release and a later revision change the
answer only at their own cutoffs. Its report exposes agreement and which
sources supplied evidence, not the readings. This checks the logic on
supplied timestamps; it does not authenticate them. The [synthetic input](../examples/cutoff-source-agreement/input.json) is included; the [full checker](../examples/cutoff-source-agreement/check.py) also requires a workspace.json that is not present in this checkout.

There is no automatic library growth across arbitrary user tasks, no
learned model provider in these proofs, and no exhaustive general-purpose
program search.

## Hosts and execution

| Primary source | Decision for AtomLoom | Evidence required |
|---|---|---|
| [Temporal event history](https://docs.temporal.io/encyclopedia/event-history), [activities](https://docs.temporal.io/activity-definition), [worker versioning](https://docs.temporal.io/production-deployment/worker-deployments) | Pin plan and runtime revisions and recover from recorded outcomes rather than replaying confirmed actions. | Crash after provider receipt but before local persistence; reconcile by idempotency key. Do not promise exactly-once external effects. |
| [Camunda workers](https://docs.camunda.io/docs/components/concepts/job-workers/#timeouts) | Distributed execution is at-least-once; fence updates by the current lease epoch. | Two workers may compute after expiry, but only the current lease can commit. Writes still need an independent provider ledger. |
| [n8n queue mode](https://docs.n8n.io/deploy/host-n8n/configure-n8n/scaling/enable-queue-mode.md) and [Windmill flow architecture](https://www.windmill.dev/docs/flows/architecture), [worker groups](https://www.windmill.dev/docs/core_concepts/worker_groups) | Keep the local host broker-free. For a distributed host, queue opaque execution IDs and route by exact installed capabilities and versions. | Persist state outside notifications and test compaction, replay, worker isolation and revocation. |
| [OPA integration](https://www.openpolicyagent.org/docs/integration) and [decision logs](https://www.openpolicyagent.org/docs/management-decision-logs) | Separate policy evaluation from enforcement; preserve decision version and safe reason separately from secret inputs. | Changing authority after planning must deny before dispatch. No mandatory OPA dependency. |
| [OpenAPI Arazzo 1.1.0](https://spec.openapis.org/arazzo/v1.1.0.html) | Import a checked local subset of typed operation references, explicit dependencies, named outputs and success criteria. | Run fixture imports with networking disabled. Unsupported constructs are rejected; import never grants a capability. |
