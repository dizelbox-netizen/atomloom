# Verify a frozen scored holdout from Python

```python
from atomloom import Engine

report = Engine("/path/to/atomloom").verify_scored_holdout_groups(
    "frozen.json", "holdout.json", expect_artifact=reviewed_sha256,
)
if report.pooled_passed and report.failing_groups:
    print("The pooled mean passed, but at least one group missed the floor.")
```

Use `await AsyncEngine(...).verify_scored_holdout_groups(...)` for the same
immutable `ScoredHoldoutGroupsReport` in an async host. The method uses one
local `scored-experiment-verify-groups` invocation. It neither selects
candidates nor promotes a result.

`expect_artifact` is the expected SHA-256 of the exact artifact bytes. The
native verifier checks it first, then checks the holdout against the raw
pin already committed in that artifact. The report contains bindings,
aggregate counts, status and the pooled-pass flag, never group labels,
scores, case IDs, input values or outputs. A failed check raises
`EngineError` and returns no partial receipt. This check does not establish
dataset independence or approval.
