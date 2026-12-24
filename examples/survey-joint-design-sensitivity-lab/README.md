# Same estimated survey total, different design uncertainty

The 50-step editable formula compares two pairwise sampling assumptions
using two synthetic sampled units; 13 structured outputs include each
Horvitz–Thompson estimate, its exact design variance, an independent
Poisson-inclusion benchmark, and audit/equality flags. Import and inspect
[workspace.json](workspace.json) in Studio before explicitly running a pure
preview, or run using the stock CLI from this directory:

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input.json
```

The base observed values are 4 and 3, with marginal selection probabilities
1/2 and 3/4. If their simultaneous probability is 1/4 vs 1/2, the estimated
population total remains **12** for both supplied designs but their design
variance estimates are **4** and **52**, versus **36** under independent
selection. This is a design-assumption sensitivity example, not a
selection recommendation.

| Scenario | Workspace | Exact input/output fixtures |
| --- | --- | --- |
| Same total, variance differs | [workspace.json](workspace.json) | [input](input.json), [expected](expected.json) |
| Independent selection check; both designs match benchmark | [workspace-independent.json](workspace-independent.json) | [input](input-independent.json), [expected](expected-independent.json) |
| Negative variance estimate retained, flagged rather than clipped | [workspace-negative.json](workspace-negative.json) | [input](input-negative.json), [expected](expected-negative.json) |
| Signed measurement values reverse the variance contrast | [workspace-signed.json](workspace-signed.json) | [input](input-signed.json), [expected](expected-signed.json) |

## Input/output

- `sample`: exactly two closed records
  `{value:int64,p_numerator:int64,p_denominator:int64}`. First-order
  probabilities must be positive and at most one. Both denominators must
  exactly match `scale` (1–1,000,000).
- `baseline_joint`, `candidate_joint`: 2×2 square symmetric matrices of
  positive integer weights divided by scale; each diagonal must match the
  corresponding sample record numerator in its original order. Pairwise
  inclusion bounds are validated by the HT atom. Unsupported or inconsistent
  shapes, probabilities, types and bounds refuse the entire formula.
- `baseline_design`, `candidate_design`: sample count, HT total, design
  variance, variance-nonnegative flag. `independent_benchmark`:
  Poisson-inclusion total and independent-inclusion variance from the same
  two sampled rows. All rationals are reduced numerator/denominator strings.
- The remaining Boolean outputs identify exact same total, same variance,
  when equal totals hide different variance estimates, per-design
  agreement with benchmark total/variance, and any negative variance.
  No design choice is issued.

See the [research note](../../docs/survey-joint-design-sensitivity-lab.md)
for interpretation limits. The independent checker uses Python Fraction
arithmetic and directly expands the symmetric HT variance into diagonal
and off-diagonal contributions. It compares 19 exact scenarios and
15 whole refusals using both DSL forms, four byte-pinned Studio workspaces
and eight stale pin refusals:

```sh
python3 -B check.py /absolute/path/to/atomloom EXPECTED_CLI_SHA256
```

The fixtures are synthetic arithmetic examples, not measured survey
results, population inference, confidence/significance, deployment or
profit predictions.
