# Same mean, different degradation burden

Open [workspace.json](workspace.json) in Studio to load the editable
31-step formula and its synthetic input, then inspect and explicitly run
the pure preview. Or use the CLI in this directory:

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input.json
```

## Study

Two bounded homogeneous Markov models, both initialized with 50/50 state
weights, are compared over seven transitions. The baseline tends to remain
in the current state (90% self-transition); the candidate tends to switch
states (90% switch-transition). State 1 represents hypothetical degradation,
and state 0 normal operation. Both models have exactly four expected
degraded positions out of eight. Yet the exact probability of eight
degraded positions is **4,782,969/20,000,000** (about 23.9%) vs
**1/20,000,000** (0.000005%). The probability of any visit to degradation
by position seven is **15,217,031/20,000,000** versus
**19,999,999/20,000,000**. The persistent model has greater probability
of entirely degraded paths but less probability of ever touching that state.
The distinction matters when a process has distinct costs for prolonged
degradation and isolated interruptions.

The formula explicitly reports `mean_hides_distribution_difference=true`,
not an optimal candidate. It also checks the occupation mean against
independent cumulative unit reward for each model.

| Scenario | Workspace | Inputs / exact expected output |
|---|---|---|
| Equal means, different persistence | [workspace.json](workspace.json) | [input](input.json), [expected](expected.json) |
| Different initial/transition assumptions, shorter horizon | [workspace-shift.json](workspace-shift.json) | [input](input-shift.json), [expected](expected-shift.json) |
| Identical transitions | [workspace-identical.json](workspace-identical.json) | [input](input-identical.json), [expected](expected-identical.json) |
| Zero transitions: initial occupancy only | [workspace-zero.json](workspace-zero.json) | [input](input-zero.json), [expected](expected-zero.json) |

## Contract

- `initial_weights`: exactly two nonnegative integer weights, positive sum.
- `baseline_transitions`, `candidate_transitions`: exactly two rows of
  two nonnegative integer weights, each row with positive sum.
- Each weight ≤1,000,000; separate initial and row normalization.
- `steps`: integer transitions 0–16; `high_burden_threshold`: integer 1
  through steps+1 inclusive. Invalid values refuse the entire formula.
- The 22 named outputs include both full count distributions and means,
  first-hit CDFs and horizon first-hit rows, individual exact high-burden
  probability bins, zero-visit and all-visit bins, independent reward means
  and consistency checks, plus explicit equality comparisons. High-burden
  bins are **not an aggregated tail probability**. All rational probabilities
  are reduced numerator/denominator strings.
- All arithmetic is exact under supplied assumptions. No real telemetry,
  forecasting guarantee, deployment, external operation or recommendation.

The [research note](../../docs/markov-degradation-burden-lab.md) describes
limitations and the three Markov atoms. The independent Python verifier
enumerates nonzero finite paths with Fraction arithmetic, checks 18 scenarios
and 13 whole refusals under both DSL formats, and verifies all four Workspaces
using source-byte and plan pins plus eight stale pin refusals:

```sh
python3 -B check.py /absolute/path/to/atomloom EXPECTED_CLI_SHA256
```
