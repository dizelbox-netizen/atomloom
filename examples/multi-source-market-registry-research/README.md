# Multi-source saved market registry research

This is one editable **pure** formula for comparing two saved snapshots from multiple
sources, such as listings or products. It contains only stock registered atoms
and one small named definition in the same source which exposes every integer
operation of the comparable-price heuristic. No site-specific extractor, real
URL access, browser session, network request, file write, background polling,
purchase, trade or source approval is performed. All supplied fixture records and
removal evidence are synthetic.

## Open or run

- Explicitly load Gallery card `multi-source-market-registry-research` or open/import `workspace.json` in AtomLoom Studio's Workspace editor. It has the
  exact editable formula text and input JSON. Inspect the graph and edit the input;
  Preview runs only the supplied pure data, not actual websites.
- `flow.loom` is the complete text formula; `flow.loom.json` is the exact compiled
  portable JSON form. `contract.json` is the compiled native typed I/O contract.
- Run an owned local binary explicitly:

  ```sh
  atomloom run-text flow.loom --input input.json
  atomloom run flow.loom.json --input input.json
  ```

- To check both representations and their exact expected results:

  ```sh
  python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256_OF_BINARY
  ```

## Input contract

All input JSON is explicit and inspectable.

| Field | Shape | Meaning |
|---|---|---|
| before_at, current_at | signed int64 | Strictly increasing supplied snapshot ticks, same timescale. |
| observations | records | Up to 128 combined positive observation rows, closed {id,source,at,cohort,price_minor}; id is an identity supplied by caller, source is declared, at exactly one of two ticks, cohort is declared comparable class (nonempty), price_minor exact positive int64 ≤1,000,000,000,000 in one common minor-unit currency/scale. |
| sources | array | Two to sixteen unique source labels, validated by the source-agreement atom. |
| coverage | records | Exactly one {scope,complete} per declared source, in source-roster order, representing caller-declared **current** snapshot completeness for the same query scope. |
| removals | records | Up to 128 closed {id,source,at,evidence}, only at current_at and only a known same-source prior identity; evidence nonempty supplied string. Simultaneous observed and removed same pair is refused. |

Duplicate identity/source observations within a single snapshot, unknown source,
conflicting comparable cohort within one identity/snapshot, invalid price,
third timestamp, omitted field, unknown/contradictory removal and mismatched
coverage cause refusal. Comparable group membership and identity matching
are caller inputs, not inferred or independently authenticated.

The formula deliberately makes lexical source-label precedence visible in
`records.order_by` then `records.unique_by`. Dedup produces one representative per
supplied identity; source price disagreements remain in the source agreement
outputs. This precedence is a deterministic policy, not a claim about whose
price is true. Change the formula if a different policy is desired.

## Output and interpretation

| Output | Meaning |
|---|---|
| before_at,current_at | Supplied snapshot times. |
| prior_entities,current_entities,new_entities | One lexical-source chosen observation per identity for each snapshot; new relative to the supplied prior observation set, not necessarily newly advertised. |
| prior_source_agreement,current_source_agreement | Explicit known, not supplied and agreement/disagreement/insufficient evidence by identity and source. |
| presence_without_explicit_removal | Per source and identity: new, observed, not_observed_in_complete_scope, or unverified. Explicit positive removals excluded here and shown separately. |
| explicit_removal_evidence | Original caller-supplied positive removal evidence. This is not a verified sale, and only removes the same source's current registry observation. |
| next_registry | Last known source/identity rows: positive current observations, plus prior rows not re-observed or explicitly removed. Missing rows retain original at; absent/unverified is not silently removed. |
| paired_prices,changed_prices,price_delta_scores | Matching **same-source, same-identity** prior/current prices, changed subset, and exact decimal after-minus-before score. Score original ordinal indexes changed_prices. Source changes alone are not price changes. |
| comparable_reference | Prior snapshot only, one observation per identity, nearest-rank Q1 (25th percentile), Q3 (75th percentile), reference_count per caller-supplied cohort. |
| comparable_review | Current identity representatives with at least four prior same-cohort identities: exact doubled fences (5×Q1−3×Q3, 5×Q3−3×Q1), price and classification. Equality with either fence stays inside. |
| unbenchmarked | Current identities whose comparable prior reference group is missing or has fewer than four identities; no invented comparison. |

The explicit 1.5-IQR rule is a descriptive price-screening heuristic and not a formal
statistical outlier test, appraisal, fair-value estimate, sale confirmation,
investment advice, return forecast or profitability guarantee. No future data
is used in the earlier comparable reference; caller must establish the actual
time availability and meaningful comparability of records. For each other
comparison provide genuine positive observations at the relevant two ticks.
`next_registry` records last-known observation times and may include older ticks;
do **not** relabel stale retained rows as fresh observations or feed the entire
last-known registry as a fresh before snapshot. Persisting and collecting
future evidence is a separate caller-controlled workflow.

## Synthetic example

- Two sources describe h1 differently; it is counted once in the current identity
  view, with the source disagreement still visible.
- Same-source changed prices: north h1 +400, south h1 −5, north h2 −20 minor units.
- h7 has explicit caller-supplied source removal evidence.
- h8 was not seen in a partial current scope and is unverified; h9 was not seen in
  a declared complete scope. Both remain last-known records; neither is called sold.
- h10 and h11 are new relative to the supplied prior snapshot.
- Compared with five prior village identities (Q1=120, Q3=160), h1's selected
  price 500 is above the heuristic band [60,220]. h6 and h11 are unbenchmarked.

Русский: это готовая формула для анализа **двух сохранённых снимков**, а не сборщик
сайтов. В Studio импортируйте `workspace.json`, изучите все шаги, замените учебный
JSON своими разрешёнными данными и запускайте вручную. Отсутствие объявления
не означает продажу; только отдельное положительное свидетельство удаления
снимает запись именно этого источника из выдаваемого реестра.
