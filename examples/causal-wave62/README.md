# Causal model laboratory

The synthetic graph has an instrument (node 0), exposure (1), mediator
(2), outcome (3), and a common cause (4). The common cause is not in the
supplied observed adjustment candidates. The classical front-door
screen passes, no allowed back-door set exists, and the conservative
instrument screen passes. A Bayesian DAG query under intervention gives
evidence mass 1/2 and conditional probability 3/4; a separate explicitly
specified structural model uses shared exogenous assignments and gives
factual evidence mass 1/4 and counterfactual conditional probability 1.
These are exact model results, not observational causal evidence.

`formula.json` and `formula.loom` expose all eight atoms and structured
inputs/outputs. The checker independently enumerates simple paths
rather than moralizing, exhausts all eight three-node forward DAGs with
conditioning choices, checks tiny-DAG Markov equivalence by all
conditional separation statements, and uses exact probability products
and recursive counterfactual evaluation. It verifies raw CLI stdout
parity and type-exact JSON in both formula forms.

```sh
python3 -B check.py --oracle-only
python3 -B check.py /absolute/path/to/atomloom EXPECTED_BINARY_SHA256
```

Standalone oracle ran: 130 case oracles and the eight-operation fixture.
Native dual-DSL and Go tests (including 12 refusal cases) remain pending.
