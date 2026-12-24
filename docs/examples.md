# Local examples

Selected standalone examples have their own runners and fixtures.

- [Saved Server-Sent Events](../examples/saved-event-stream/) decodes complete events from supplied text and filters by exact event type, without opening a connection.
- [Saved SSE round-trip](../examples/saved-event-stream-roundtrip/) encodes exact event records as a complete transcript and verifies the records by replaying it offline.
- [Saved trace log correlation](../examples/saved-trace-log-correlation/) decodes supplied W3C traceparent values, groups exact trace IDs and reports both unmatched sides without merging duplicate logs.
- [Saved trace-state review](../examples/saved-trace-state-review/) decodes a single ordered tracestate value and looks up one exact vendor key without editing it.

- [Point provenance audit](../examples/point-provenance-audit/) compares imported GeoJSON and GPX points with supplied controls. It detects axis mismatches without guessing coordinates or certifying their accuracy.

- [PNG regression](../examples/png-pixel-regression/) compares exact decoded RGBA8 samples and emits an inert mask.
- [GPX segments](../examples/saved-gpx-segment-summary/) adds distances only between adjacent points in each segment.
- [Point-in-time Lab](../examples/point-in-time-lab/) materializes release-aware cases and verifies one frozen choice on a separate cutoff.

- [EPUB local spine](../examples/epub-local-spine/) reads a small supplied ZIP in declared order and shows one inert XHTML chapter.
- [Signed Canvas chart](../examples/local-chart-layout/) shows exact CSV values and native geometry in Studio.
- [SQLite schema audit](../examples/sqlite-schema-audit/) compares supplied metadata; it does not open a database.

- [Parcel billing](../examples/parcel-billing/) computes a dimensional quote and checks an invoice against a tariff. Each formula ships in both text and JSON.
- [Nested parallel restart](../examples/nested-parallel-restart/) runs two independent quotes through a nested formula and resumes from a checkpoint in Go or Python. The test distinguishes replay before the join from recovery after the result is stored.

Run `go run ./examples` at the module root to compare all checked-in example outputs
with their expected objects. Run a single case with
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
| data-quality | Detect invalid fields and references in a small table. | A local pure audit; also runnable from the CLI or Studio. |
| offline-feed-digest | Parse two formats, match an XML path and keep both source-scoped items. | Synthetic RSS and Atom document strings only. |
| offline-feed-changes | Read an OPML folder and separate one change from one new item. | Two local JSON Feed snapshots. |
| text-capacity | Choose addition or multiplication and reject an invalid request. | Equivalent text and JSON formulas with IF, ASSERT and SWITCH. |
| civil-sla | A Friday request is due on Wednesday when Monday is a holiday. | Explicit synthetic holidays; time zones and external calendars are not needed. |
| metrics-report | Distinguish pooled p95, per-window p95 and threshold counts. | Pure synthetic measurements. |
| text-parallel | Evaluate branches with equivalent text and JSON formulas. | Pure arithmetic; deterministic named results. |
| money-reconciliation | Split minor units without losing or creating a unit. | Synthetic arithmetic; no payment. |
| html-structure | Select page elements and extract metadata and table structure. | Static local HTML, no browser or network. |
| archive-digest | Read a Unicode member and round-trip compressed text. | In-memory ZIP and GZIP; no extraction to disk. |
| url-data | Resolve relative links and preserve repeated query entries. | Pure typed transformations, no HTTP requests. |
| json-paths | Resolve, replace and remove a typed JSON field. | Local data, exact integers and explicit null handling. |
| snapshot-reconciliation | Reconcile keyed additions, changes and removals. | Pure snapshots; does not update a database. |
| literal-subtitle-roundtrip | Normalize SRT cue headers and line endings without interpreting text. | UTF-8 subtitles, exact milliseconds, no media/transcription. |
| guarded-json-edits | Diff nested object keys and apply only if edited paths still match the original. | Exact old values, literal keys, explicit null vs absence; no writes. |
| exact-measurement-units | Convert signed duration and storage measurements without rounding or intermediate wraparound. | Explicit compatible units; no rates, timezone or live reading. |
| line-change-audit | Report exact unchanged, removed and added line ranges and reconstruct both texts. | Preserves original line endings; never applies a patch or changes files. |
| literal-mail-metadata | Extract selected descriptive headers and a declared media type without looking inside a message body. | Synthetic archived text only; no address headers, attachment processing or delivery. |
| text-step-cache | Opt in to bounded within-execution reuse for an exact pure native step. | Same JSON/text plan with exact int64; native call counters are tested separately. |
| dependency-cycle-audit | Locate mutually dependent task groups, self-loops, and acyclic singletons. | Synthetic graph analysis; never schedules or dispatches jobs. |
| text-step-recovery | Author existing retry and fallback controls in text and JSON with one exact compiled plan. | Exact signed integers; no added policy or external action. |
| text-step-timeout | Apply a cooperative deadline to one typed pure step in either text or JSON. | Identical plan and exact integer results; no external action or scheduler. |
| typed-structure-diagnostics | Validate nested JSON against explicit literal shape rules and show mismatch paths without payload values. | Synthetic documents test absence, nullable fields, exact integers, and closed objects. |
| declared-api-lint | Check an OpenAPI declaration against a local compiled app's routes by exact method and path. | Declaration-only scope; no listener, requests or schema validation. |
| telemetry-sequence-audit | Deduplicate exact retransmissions, report inclusive missing ranges, and render them as HTML. | Synthetic out-of-order feed; no packet transfer or input writes. |
| csv-escape-preflight | Report exactly which selected CSV cells the current exporter would escape. | Coordinates only, no data values or spreadsheet execution. |
| exact-sensor-fit | Compute both covariance definitions and a least-squares fit with exact rationals. | Three synthetic integer measurements; no floating-point rounding. |
| static-table-report | Render a typed read-only table fragment with literal text and exact integers. | No page or browser effects; all data becomes escaped text. |
| state-transition-audit | Reconstruct operational state spans and dwell time, then report an undeclared transition. | Synthetic timeline; no policy enforcement or dispatch. |
| location-pair-review | Find unambiguous cross-source coordinate pairs and consult approximate distances. | Known spherical distance and deliberately ambiguous example records. |
| telemetry-freshness | Distinguish missing data from expired observations. | [Local JSON and HTML route replay checker](../examples/freshness-board/smoke.py). |
| weighted-capacity | Break weighted demand into constant intervals and locate capacity violations. | Synthetic integer workloads; also exercised in a [locked capacity app checker](../examples/workbench-capacity-app/verify.sh). |
| scheduled-capacity | Compare weighted demand with a changing capacity schedule. | Maintenance and staffing example with exact integrated deficits. |
| robust-integer-summary | Report robust spread and exact weighted percentiles without expanding samples. | Synthetic signed values and large integer weights. |
| imported-workbench-plan | Import typed CSV, report schema drift, and compute ready batches and exact critical path. | Synthetic graph analysis only; no tasks are dispatched. |
| synthetic-sensor-reconciliation | Use only a fresh past reference and summarize exact paired errors. | Synthetic measurements; the nearest future reference is never used. |
| availability-overlap | Report clipped overlap counts, idle gaps and peak concurrency. | Exact half-open synthetic intervals; duplicates contribute to overlap. |
| causal-step-series | Query earlier step values and integrate over a half-open interval. | Synthetic signed values; exact arithmetic without future samples. |
| typed-json-intake | Parse exact mixed arrays and record batches, then summarize structure. | Pure text parsing, with no payload values in the structural summary. |
| typed-record-pivot | Reshape selected columns into long rows and back without coercion. | Exact int64, explicit null, nested values and typed identity. |
| typed-record-order | Sort by two keys, assign dense ranks and preserve partition order. | Exact bounds, typed values and explicit null. |
| exact-matrix-views | Transpose a rectangular table, then select columns in a requested order. | Preserves nested values, null and exact integers. |
| ordered-sequence-patch | Apply a contiguous change and restore the exact original array. | Pure local values, explicit null and signed int64 bounds. |
| closed-temporal-buckets | Group irregular signed timestamps into explicitly closed windows. | No invented points or contribution from an unfinished window. |
| markdown-structure | Extract visible headings, fenced code and section bodies. | Literal text only; no Markdown rendering or execution. |
| record-shape | Fill an absent field, drop an obsolete column and swap two field names. | Preserves explicit null and exact int64. |
| civil-date-interop | Decode an ISO week crossing New Year and enumerate a leap-day range. | Exact date-only Gregorian calculations. |
| typed-csv | Validate an ordered header and decode exact int64, booleans and text. | Pure local data; retains the original CSV for audit. |
| interval-coverage | Merge intervals, find overlaps and subtract reserved time. | Exact half-open integer intervals across signed boundaries. |
| grouped-integer-metrics | Compute exact keyed summaries and nearest-rank percentiles. | Pure synthetic quantities with mixed typed keys; no rounding. |
| unicode-word-context | Map words and two-word contexts back to the original text. | UTF-8 byte offsets, decomposed accents, Cyrillic, CJK and CRLF. |
| json-lines-roundtrip | Encode and decode two records with Unicode and exact signed limits. | Local data only; output is deterministic JSON Lines. |
| composite-record-join | Enrich orders and separate unmatched rows by tenant and product. | Pure joins; exact int64 and its string representation stay distinct. |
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
