# JSON:API source ingestion triage Lab

Open/import workspace.json in Studio, Inspect the TRANSFORM evidence and its editable local formula. Actual pure atoms compose record filters, counts, gates and output setters, not a bespoke extractor. Explicit Preview uses the saved sample. Text and portable JSON are editable.

Input sources (unique caller labels; maximum 32) each contain a saved JSON:API single primary resource document with explicit top-level links object, saved OpenAPI JSON document with named inline object schema, and schema_name.

| Policy outcome | Meaning |
| --- | --- |
| refused | Primary resource member collides between attributes and relationships, or uses reserved type/id. Refusal overrides review. |
| review | No collision, but unresolved relationship identifier, links-only relationship, required property without local declaration, or missing explicit next-slot marker. |
| accepted | None of these observed conditions in the supplied evidence. Null next marker is distinct from missing. |

Output gives material partitions, per-source structured diagnostics and exact counts. Seven synthetic sources: **2 accepted, 4 review, 1 refused**. Missing local declarations or unresolved relationships are not necessarily protocol violations. This policy only fits acquisition contracts which intentionally require explicit next marker; pagination is not mandatory for single-resource documents.

Malformed evidence (duplicate resource identity, invalid next link, repeated required name, malformed saved JSON, duplicate label or >32 rows) refuses wholly. No saved source body, links target or record identity is copied into report; caller labels and local schema/collision member names are emitted.

No real ingestion, fetch, source ranking, contract-version comparison, registry write, full schema validation, provenance or actual pagination completeness claim.

Offline proof with a trusted pre-built CLI:

```sh
python3 check.py /path/to/atomloom --expected-cli-sha256 EXACT_SHA256
```

The independent oracle computes evidence partitions and verifies both DSLs, Workspace parity, changed cases, whole and stale-pin refusals.
