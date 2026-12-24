# AtomLoom

**The future of programmable research.** AtomLoom is an open-source
execution environment for building transparent, repeatable computations,
automations, applications and research laboratories from small, typed,
versioned operations (atoms).

Compose atoms and control operators into editable formulas with structured
inputs, outputs, and observable execution steps. Run and inspect them through
the Go engine, Python SDK, CLI or AtomLoom Studio.

Our thesis is that the next generation of AI tools should do more than
produce answers: they should generate hypotheses, construct executable
experiments, evaluate alternatives, verify outcomes and retain successful
procedures. AtomLoom aims to provide the reusable execution foundation for
that future, with explicit contracts and evidence rather than opaque scripts.

По-русски: AtomLoom — основа для программируемых исследований, автоматизаций
и интеллектуальных систем. Из атомов можно составлять прозрачные формулы,
строить исследовательские лаборатории, сравнивать гипотезы и проверять
результаты на независимых данных.

## Quick start

[Быстрый старт на русском: Studio, каталог и готовые формулы](docs/quickstart-ru.md).

With Go 1.25 or later, start Studio from this checkout:

```sh
GOWORK=off go run ./cmd/atomloom studio
```

Open [Studio](http://127.0.0.1:7071/) on that computer, then search its
catalog for `multi-source-market-registry-research`. Open the editable
formula or import its [Workspace](examples/multi-source-market-registry-research/workspace.json).
Opening a formula does not execute it.

## Run your first research laboratory: reconcile a multi-source registry

The included synthetic exercise compares two saved snapshots of a market
registry. It reconciles supplied identities across sources, finds new entries,
compares same-source prices, retains last-known observations and flags
price disagreements and comparable-group outliers. All the operations and
their dependencies are visible in the [formula](examples/multi-source-market-registry-research/flow.loom);
the [inputs](examples/multi-source-market-registry-research/input.json) and
[expected output](examples/multi-source-market-registry-research/expected.json)
are structured JSON. No website, account or external request is involved.

Run exactly the same formula from the CLI:

```sh
GOWORK=off go run ./cmd/atomloom run-text examples/multi-source-market-registry-research/flow.loom --input examples/multi-source-market-registry-research/input.json
```

The bundled result includes two newly observed identities (`h10`, `h11`).
The prices for `h1` disagree across the two sources; its north-source price
changed from 100 to 500 minor units (delta +400). The selected representative
price is above the comparable prior-snapshot band [60, 220].
`h8` is unverified because its source scope was partial; `h9` was not observed
in a declared complete scope. Both stay in the last-known registry. A separate
synthetic removal record for `h7` removes its source row; it does not prove a sale.

**Change one observation and run again in Studio.**

1. Choose **Inspect** to see the typed inputs/outputs and step dependencies.
2. Open **Build typed sample inputs**, then **Load structured values from JSON**.
   In `observations`, find the row with `id` = `h1`, `source` = `north`,
   `at` = 20. Change only `price_minor` from 500 to 220.
3. Choose **Validate and apply structured sample** and confirm the change.
   Inspection and Apply do not run the formula. Then choose **Preview** explicitly.
4. Compare the structured result. The expected north-source delta becomes
   +120; `comparable_review` changes from `above_reference_band` to
   `inside_reference_band` at the inclusive upper boundary. The two sources
   still disagree, and the prior reference band and missing/removal evidence
   remain unchanged.

This is a reproducible change to fictional input, not a live scrape, appraisal,
or investment result. See [the complete input/output contracts and assumptions](examples/multi-source-market-registry-research/README.md)
and [structured input editing](docs/studio-structured-sample.md).

### See actual parallel branches

The registry comparison above does not use an explicit `parallel` block. To
observe one, open the catalog example `dual-saved-pagination` or import its
[Workspace](examples/dual-saved-pagination/AtomLoom-Dual-Saved-Pagination-Workspace.json).
Its [source](examples/dual-saved-pagination/flow.loom) declares
`parallel sources workers 2` with separate saved-capture branches `main` and
`source_b`. Neither branch opens a website.

Choose **Inspect**, then **Preview with live progress** for one explicit run.
The ordinary progress list shows completed top-level steps. The separate
parallel-branch panel (Фактическое выполнение ветвей parallel) displays each
branch's observed start/end-derived duration and, for a complete successful
trace, whether their invocation intervals overlapped. Tiny pure branches can
finish without overlap; overlapping intervals do not establish simultaneous
CPU execution. An incomplete trace means overlap is unknown. The expected
outputs are two rounds per source: A stops at a repeated cursor
(`repeated_cursor`), B at the end (`end_of_capture`). See
[parallel execution evidence](docs/studio.md#actual-parallel-branch-evidence).

For catalog and language discovery, run:

```sh
export GOWORK=off
go run ./cmd/atomloom catalog
go run ./cmd/atomloom atoms
go run ./cmd/atomloom operators
go run ./cmd/atomloom schema
```

## Extend from another module

In a separate development directory, use `go work init ./consumer ./atomloom`
with the two module directories. Run `go run .` in the consumer with that
workspace enabled. The module does not need a published release.

```go
package main

import (
	"context"
	"fmt"
	al "github.com/dizelbox-netizen/atomloom"
)

func main() {
	var r al.Registry
	err := r.Register(al.Func{
		Descriptor: al.Spec{Name: "example.greet", Version: "1.0.0", Inputs: al.Ports{"name": al.String}, Output: al.String, Effect: al.Pure},
		Apply:      func(_ context.Context, in al.Inputs) (any, error) { return "Hello " + in["name"].(string), nil },
	})
	if err != nil {
		panic(err)
	}
	f := al.New("hello", al.Ports{"who": al.String})
	f.Outputs["result"] = f.Add("say", "example.greet@1.0.0", al.Args{"name": al.Ref("inputs.who")})
	p, err := al.Compile(r.Snapshot(), f)
	if err != nil {
		panic(err)
	}
	out, err := p.Run(context.Background(), al.Inputs{"who": "world"})
	if err != nil {
		panic(err)
	}
	fmt.Println(out["result"])
}
```

## Choose an entry point

Кратко по-русски: [как открыть, проверить и запустить формулу в Studio](docs/studio-quickstart-ru.md).


| Need | Entry point |
| --- | --- |
| Discover the active language and registry | `Compiler.Catalog`, `Snapshot.Lookup`, `Operators` and `Schema` |
| Check a formula without execution | `Compiler.Validate` or `Compiler.ValidateJSON` |
| Check runtime input types | `Compiler.CompileJSON` and `Plan.ValidateInputs` |
| Inspect missing targets and permissions | `Compiler.Gaps` and `Plan.Capabilities` |
| Call one operation | `Compiler.Invoke` with its exact key and named arguments |
| Combine operations in Go | `New`, `Add`, `Block` and `Compile` |
| Load a document | `Parse`, `Compiler.Compile`, `Plan.Explain` and `Plan.Execute` |
| Add a capability | Register an `Atom` or `Func` before taking a registry snapshot |
| Process pages, timers or events | `process.Host` with a caller-owned store and clock |
| Reopen a reviewed local POST route as an editable Studio workspace | [`atomloom app-route-workspace`](docs/applications.md#reopen-a-locked-api-route-in-studio) |
| Serve a local JSON/HTML application built from formulas | `atomloom serve` or `apphost.Compile` |
| Check a locked POST request without running its formula | [`atomloom app-check-request`](docs/applications.md#check-a-locked-post-request-without-execution) |
| Edit, inspect and preview a pure formula locally | [AtomLoom Studio](docs/studio.md) |
| Execute or read results from a local private pure-work queue | [AtomLoom Worker](docs/worker.md) |
| Plan, search and execute pinned local packs | `atomloom hub-plan`, `atomloom hub-search`, `atomloom hub-run`, and `packs.Library` |
| Compare candidates or group synthetic traces for review | [Offline Lab](docs/draft-review.md) and [compile-only review worklist](docs/trace-motifs.md) |

For example, the following call is independent of any formula file or service.

```go
c := atomloom.Compiler{Atoms: std.Registry().Snapshot()}
v, err := c.Invoke(ctx, "text.trim@1.0.0",
    atomloom.Inputs{"text": "  example  "}, atomloom.Limits{})
```

Use `github.com/dizelbox-netizen/atomloom/std` for the standard registry.
Register `webdata` explicitly to add HTML operations. The CLI includes both
sets. The core uses the Go standard library. HTML parsing uses `golang.org/x/net/html`
under its BSD license. No extension is downloaded by a formula.

- [Product workflows: registries, review rules and research labs](docs/product-workflows.md)
- [Discovery and validation API](docs/discovery.md)
- [Formula guide and execution limits](docs/formulas.md)
- [Operation catalog](docs/catalog.md)
- [Numerical series and offline metric reports](docs/metrics.md)
- [Static HTML selection, outlines and tables](docs/static-html.md)
- [Offline ZIP inventory and gzip text](docs/offline-archives.md)
- [URL components and nested JSON paths](docs/data-paths.md)
- [Pure snapshot comparison and reconciliation](docs/snapshot-reconciliation.md)
- [Exact minor units and synthetic reconciliation](docs/money.md)
- [Permissions, storage and recovery](docs/host.md)
- [Read one HTTPS resource](docs/run-http.md) or [a sequence of resources](docs/run-http-sequence.md)
- [Submit one conditional JSON request and check the result](docs/run-http-action.md)
- [Inspect a page, conditionally click a button and verify the resulting text](docs/browser.md)
- [Inspect an HTTP plan without sending requests](docs/http-plan.md)
- [Reuse HTTP connections and recheck authorization](docs/http-pool.md)
- [Working examples and offline experiments](docs/examples.md)
- [Local applications and versioned formula packs](docs/applications.md)
- [Scheduled formulas and restart recovery](docs/scheduled-jobs.md)
- [Python SDK](python/README.md)
- [Product direction and release gates](docs/product-direction.md)
- [Implementation and release checklist](docs/implementation-checklist.md)
- [Offline smoke tests for Go and Python SDK consumers](docs/sdk-smoke.md)
- [Versioned local CLI protocol](docs/protocol.md)
- [Research decisions](docs/research-decisions.md)
- [Two-input synthesis and sealed holdout verification](docs/typed-pair-lab.md)
- [Offline shape discovery in synthetic traces](docs/trace-motifs.md)
- [Development and verification](CONTRIBUTING.md)

This is a development checkout. Schema version 1 and exact operation versions
identify compatible documents. No published module version or stable Go API
is promised. Pin a reviewed checkout during development. Review changes to
plans, operation contracts and persistence formats before upgrading.

## Vision & Roadmap

The future we are building toward is a programmable digital laboratory:
a common execution environment where a researcher, developer, or AI agent
can state a problem, assemble an experiment from explicit operations, run
it on declared data, measure the outcome, and revise the experiment.
The same underlying formulas can become reusable services, scheduled
processes, data pipelines or procedures for other agents.

Rather than treating an AI-generated script as a black box, AtomLoom makes
the execution plan inspectable. The Go engine compiles typed formulas;
operations declare versions and effects; the CLI, Python SDK, Studio and
Worker provide different ways to use the execution model. Pure computations
can be repeated on pinned inputs, while external effects still depend on
host-provided permissions and runtime conditions.

### Build your own research laboratory

These working, editable examples demonstrate different kinds of research
on supplied input. Open the corresponding Workspace in Studio, or run the
text/portable formula from the CLI. They use synthetic demonstration data;
replace it with suitable approved observations when carrying out a real study.

| Laboratory | What it investigates |
| --- | --- |
| [Paper-trading ledger](examples/saved-paper-bar-ledger/) | Explicit prior-observation rules, gap handling, costs, modeled capital, wealth and drawdown. |
| [Data-source selection](examples/saved-source-selection-lab/) | Compare saved API observations by declared schema, media type, coverage, consistency and freshness. |
| [Incident handoff analysis](examples/incident-handoff-lab/) | Detect repeated transfers and returns in ordered case histories, including resolution-prefix contrasts. |
| [Multi-source market registry](examples/multi-source-market-registry-research/) | Reconcile identifiers, compare observed prices, preserve missing evidence, and flag comparable-price outliers. |
| [Scientific model calibration](examples/flow-calibration-lab/) | Enumerate parameter candidates, compare exact errors, identify a Pareto frontier, and verify a frozen choice on separately supplied holdout data. |
| [Embargoed variant comparison](examples/embargoed-variant-evidence/) | Compare experimental variants across nonoverlapping periods and check whether a selected candidate generalizes. |
| [Project capacity investment](examples/project-capacity-investment-lab/) | Compare bounded resource schedules, cost/time Pareto frontiers, and deadline/budget review shortlists. |
| [Paired alert decisions](examples/paired-alert-decision-lab/) | Compare paired model scores, exact full/partial ROC, Brier evidence, and threshold-specific utility. |
| [Sampled-state monitoring](examples/sampled-state-monitoring-research/) | Distinguish observed changes, observation gaps, uncertain cutoffs, and empty windows without inferring continuous state. |
| [JSON:API ingestion triage](examples/jsonapi-ingestion-triage-lab/) | Triage supplied saved API/source evidence under explicit acceptance, review and refusal rules. |
| [Saved document transfer consistency](examples/saved-document-transfer-lab/) | Compare exact decoded payload digest, display label and manifest evidence before a separate transfer decision. |
| [Longitudinal multi-source registry](examples/longitudinal-source-registry-research/) | Compare matching source captures, conflict runs, unilateral observations, observed reversals and overlapping transition brackets without inferring missing states. |
| [Battery dispatch tradeoffs](examples/battery-dispatch-tradeoff-lab/) | Compare supplied bounded no-export storage alternatives, exact modeled dispatch costs, Pareto tradeoffs and budget review shortlists. |
| [Markov degradation burden](examples/markov-degradation-burden-lab/) | Compare exact finite occupation distributions and first-hit probabilities, even when expected burdens are identical. |
| [Saved client release triage](examples/saved-client-release-triage-lab/) | Compare saved script-load, cookie repetition, GraphQL location and OpenAPI example evidence against explicit review criteria. |
| [Survey joint-design sensitivity](examples/survey-joint-design-sensitivity-lab/) | Compare exact Horvitz-Thompson estimates under supplied joint inclusion designs and independent benchmark, retaining negative variance evidence. |
| [Workforce queue tradeoffs](examples/workforce-queue-tradeoff-lab/) | Compare ordered queue assignments under normal/stress eligibility and capacities, preserving infeasible options and recourse tradeoffs. |
| [Provider field admission review](examples/provider-field-admission-review/) | Quarantine malformed or duplicate provider records, resolve fields using explicit provider priority, and preserve provenance/missing/conflict review. |
| [Fleet route capacity](examples/fleet-route-capacity-lab/) | Compare bounded directed route/capacity alternatives, modeled reservation/route cost and explicit Pareto review or abstention. |

[Thirteen ready-to-import Studio laboratories, sample variants and run instructions / Тринадцать готовых лабораторий Studio](docs/composable-labs-studio.md). Explore and verify the exact synthetic presets using the [Lab Cookbook verifier](docs/lab-cookbook-verifier.md).

These examples demonstrate the actual execution mechanics, not financial
returns, causal effects, live data collection, or a guarantee of scientific
validity. Such conclusions require appropriately sourced data, domain
assumptions and independent validation.

### Where it goes next

- **A broader catalog of real atoms.** Extend data, documents, computation,
  statistics, web, and application capabilities with genuine maintained
  operations; combine them into reusable formulas rather than artificial aliases.
- **Composable research methods.** Enable reusable candidate generation,
  parameter search, experiment design, independent validation, replay,
  comparative evaluation and evidence archives.
- **A community ecosystem.** Versioned atoms and formula packs with explicit
  type, effect and permission contracts that agents and developers can discover.
- **Long-running applications.** Build on durable timers, events, state,
  workers and host-approved providers to make formulas useful beyond one-shot runs.
- **Agent integrations.** Make it easier for humans and AI agents to generate,
  validate, inspect, execute and improve reusable, reviewed procedures.

AtomLoom is a development project. The roadmap describes the direction,
not a claim that every capability is already implemented or production-ready.
