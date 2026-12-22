# AtomLoom

Compile typed JSON or text workflows into reusable Go plans. Register
trusted operations in Go or call the local CLI through the Python SDK.
Use standalone runs, a local HTML/JSON app, or a private pure-work queue.

## Quick start

[Быстрый старт на русском: Studio, каталог и готовые формулы](docs/quickstart-ru.md).

With Go 1.25 or later, in this checkout:

```sh
export GOWORK=off
go run ./cmd/atomloom catalog
go run ./cmd/atomloom atoms
go run ./cmd/atomloom atom text.trim@1.0.0
go run ./cmd/atomloom operators
go run ./cmd/atomloom schema
go run ./cmd/atomloom validate examples/new-open-items/flow.loom.json --input examples/new-open-items/input.json
go run ./cmd/atomloom explain examples/new-open-items/flow.loom.json
go run ./cmd/atomloom run examples/new-open-items/flow.loom.json --input examples/new-open-items/input.json
```

The last command prints `{"count":2,"items":[{"id":"C","status":"open"},{"id":"B","status":"open"}]}`.
It keeps the current order and includes reopened items. Errors go to stderr.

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

**AtomLoom** is an extensible Go engine that compiles small, typed JSON workflows into reusable, deterministic plans built from atomic, versioned operations. It runs locally with no server, no model and no background worker: operations are registered in Go with declared types and effects, formulas are validated against a JSON schema, and every run is reproducible.

**Why it matters for AI tooling.** Modern AI tools and models are good at deciding *what* to do, but the glue around them — improvised scripts and opaque prompt chains — makes their results hard to trust and reuse. AtomLoom turns that glue into **deterministic scenarios executed dynamically**: an AI agent composes a scenario, and the engine guarantees type-safe, permission-checked, repeatable execution. Decisions stay with the model; the execution floor stays deterministic. That makes AI tools and models measurably more efficient: fewer broken runs, cheaper retries, auditable outcomes.

**Where it goes next:**

- **Bigger catalog, real connectors.** Grow the standard catalog of typed atoms (text, webdata, files) and add connectors to external services: APIs, databases, queues.
- **Community registry.** A registry of versioned atoms with explicit effect and permission contracts, so AI agents can safely discover and compose capabilities they have never seen.
- **Offline lab.** Extend `loomlab` to compare candidate formulas offline before anything ships.
- **Agentic loops.** First-class support for long-running scenarios: the process host already owns timers, events and durable state, so plans survive restarts.
- **Agent SDK integrations.** Make it trivial for coding agents (including Codex) to generate, validate, explain and run loom formulas as part of everyday maintainer workflows: PR triage, release automation, repository hygiene checks.

As the primary maintainer I would use Codex daily for exactly this loop — designing atoms, writing connectors, reviewing formulas and automating releases — and the program's API credits would go directly into maintainer automation for AtomLoom.
