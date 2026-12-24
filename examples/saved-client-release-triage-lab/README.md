# Saved client release evidence triage Lab

Import **workspace.json** in Studio; Inspect the TRANSFORM evidence and expand its local formula. The other Workspaces isolate review-only and policy-refusal-only examples. Preview explicitly runs only the local synthetic saved evidence. Both editable Loom and portable JSON are provided.

Input releases is a maximum 24 unique caller labels. Each carries saved HTML, saved individual Set-Cookie field values, saved GraphQL errors with caller-provided one-based maximum columns, and an OpenAPI named inline object schema with singular example and required list. These are supplied artifacts, not loaded from a live browser/service.

| Policy class | Conditions |
|---|---|
| refused | Literal same-src script loading declaration conflicts (against first declaration), or an actual required example key is absent. Policy refusal dominates review. |
| review | A repeated literal cookie name or reported GraphQL coordinate outside supplied bounds, absent hard failures. |
| accepted | None of these specific observations, in supplied evidence only. |

Null/false/zero example values are **present**, not missing; this is not type/schema validation. Repeated cookie names across scopes can be legitimate, so review is appropriate. GraphQL coordinate bounds depend on the supplied character-unit convention. The saved markup does not establish actual script load or execution.

Eight synthetic cases give **2 accepted, 3 review, 3 refused**. Per-case issue counts and material partitions include structured issue ordinals, names of missing example fields, and caller labels. Cookie names/values, GraphQL error messages, script src values and saved bodies are not emitted. Location issues grouped line-outside before column-outside; within each group authored order preserved.

Malformed supported evidence, duplicate release label or >24 releases causes whole formula refusal, not merely a policy-refused candidate. No network, live browser, deployment, external approval, or real production-status claim.

Run independent proof using a trusted pre-built local CLI:
```sh
python3 check.py /path/to/atomloom --expected-cli-sha256 EXACT_SHA256
```

The checker compares both DSLs and three Workspaces, exact independent outputs and four altered scenarios, six whole input refusals and stale pins.
