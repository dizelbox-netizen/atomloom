# Budgeted scored experiments: Python SDK
Use Engine or AsyncEngine with identical file-based arguments. Inputs remain local to the native CLI.

```python
from atomloom import Engine, BudgetedExperimentCandidate
engine = Engine()
result = engine.select_budgeted_scored_experiment(
    "spec.json", "validation.json", scorer="scorer.loom.json",
    candidates=[BudgetedExperimentCandidate("first", "first.loom.json", first_pin),
                BudgetedExperimentCandidate("second", "second.loom.json", second_pin)],
    artifact="frozen.json")
# Independently retain result.artifact_sha256 before accessing holdout.
if result.artifact_sha256 is not None:
    report = engine.verify_budgeted_scored_experiment(
        "frozen.json", "holdout.json", expect_artifact=trusted_retained_pin)
```

The trusted retained pin must come from the separate validation stage, not a newly recomputed digest after holdout access. The SDK passes the pin to the native CLI, which opens and validates the artifact before reading holdout bytes. The SDK does not read the holdout itself or claim provenance or independence. Selection never accepts a holdout path. Native spec budgets and floors remain authoritative; SDK checks the closed reply schema, exact integer ranges, candidate IDs/digests, plan uniqueness, returned frontier consistency and artifact-pin equality on verification. It does not independently prove the presence of every eligible frontier member or recompute the validation run. Counters are deterministic post-execution charges, not hard runtime quotas or system resource measures. Ambiguous and no-selection produce no new artifact; do not infer success from an existing path. Never use a rejected or ambiguous result to select against the holdout. Unsalted case digests are not anonymization. No automatic promotion.

Both transports enforce the profile’s 16 KiB stdout bound and 8 KiB stderr bound. The async exchange has its own broader transport cap; this adapter rejects stderr above 8 KiB before interpreting either a successful or failed response. No other SDK protocol is changed.
