# Local examples

Run `go run ./examples` at the module root to compare six actual outputs
with their checked-in expected objects. Run a single case with
`go run ./examples ticket-watch` or substitute another name below.
Each directory contains `flow.loom.json`, `input.json` and `expected.json`.
The example host registers extra operations unavailable to the plain CLI.

| Example | Observable result | Data and effects |
| --- | --- | --- |
| web-digest | Two pages become a distinct change list. | Local HTML, parsed with the real parser. |
| log-watch | One warning when a signature reaches three events. | Synthetic JSON Lines, ID deduplication and a five-minute window. |
| status-watch | Two transitions up to delivery. | Local snapshots. A live poller must supply future data. |
| bulk-check | Ordered unique results and a separate error list. | A local validator rejects one row. |
| approval-inbox | One automatic decision, one owner referral and one denial. | A local provider accepts the permitted request once. Email remains a draft. |
| ticket-watch | Compare a family trip, recheck terms, ask for approval, book, pay and issue three tickets. | Local offers, simulated owner and provider. No real booking or payment. |

The ticket test changes price, baggage and availability and drops a payment
response. The sample host simulates the decision locally. An application
must authenticate the actual decision maker.

## Capabilities

| Area | Implementation | What the host supplies |
| --- | --- | --- |
| Data, text, integer arithmetic, time and conditions | `std` | Input objects and business rules |
| HTML | `webdata.Register` | Provenance, page count and source identity |
| Network | `webdata.NewReader(...).Atom()` | Exact HTTPS origins pinned to reviewed public addresses, read authorization |
| Files | `connectors.Files` | A private `os.Root`, single-component filenames and overwrite policy |
| Browser | `connectors.Browser`, `Browse` and `Session` | A per-run browser client with cancellation-safe close |
| Mail, alerts, applications, tickets, payments, logs, models | Interfaces in `connectors` | Authenticated adapters and policy. Examples use synthetic data. |

## Offline search

From the module root, use a new output path on every run.

```sh
go run ./cmd/loomlab -seed 42 -out ./trial-42
```

The command enumerates 216 combinations, ranks only the training set and
writes the winner before opening validation. Ranking follows the fixture
contract, with wrong outputs first, then unnecessary reviews and lexical
option order. It records a seeded local mutation, pauses the original
candidate, evaluates a current-view check against regression cases, then
writes the frozen candidate before opening the independent set. The
winner remains a draft. Use `-stage train` or `-stage repair` to stop at
the respective boundary. The JSON report distinguishes correct answers,
proper and excess reviews, wrong answers, missing observations, violations,
coverage and timings. Expect physical timings to vary.

The datasets are small and synthetic. A repeated holdout is a regression
check. Use new independent examples to estimate future accuracy. For other
workflows, implement `lab.Source` or `lab.Planner`. Keep expected answers
outside candidate input. `Scenario.Replay` accepts only permitted reads
matching version, request hash, state and observation time. A missing
record returns `replay_miss`. `Infer` requires explicit lineage across
traces. Treat inferred fragments as proposals requiring new tests.
