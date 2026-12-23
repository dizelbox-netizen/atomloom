# Two-input literal-expression synthesis: saved timestamp lag

This synthetic example has two named inputs, a saved object record and a
baseline timestamp string. The caller supplies possible field literals
`observed_at` and `reported_at`, and only the pure `object.get_string` and
`time.delta` operations. The compile-only bounded search enumerates eight
structural plans; no records or test cases are read during generation.

```sh
atomloom literal-expression-candidates goal.json --expect-goal SHA256_OF_EXACT_GOAL
python3 check.py /absolute/path/to/atomloom --expected-cli-sha256 TRUSTED_BINARY_SHA
```

The returned exact canonical formula strings and hashes are separately passed
to existing `experiment-select`. Equal timestamps leave four valid
hypotheses tied, no artifact. Contrasting labels distinguish observed-time
minus baseline from the other orientations/fields, and a separately pinned
offset holdout verifies two signed results: +7200 and −3600 seconds. No
generalization, automated deployment, live monitoring, or performance claim.
