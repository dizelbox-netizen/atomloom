# Saved negotiation and coalition laboratory

The editable formula evaluates explicit synthetic two-player payoff tables:
zero-sum minimax, pure Nash/Pareto, strict pure dominance, welfare-maximizing
correlated equilibrium, and regret of a supplied mixed profile. A separate
cooperative table yields Shapley allocation and an actual core audit. A
majority-game table yields least-core slack and a second actual core audit
of its returned rational allocation.

All 11 steps, typed inputs and exact expected outputs are visible. The
normal-form games and coalition examples are separate synthetic scenarios,
not inferences about real participants or recommended actions.

```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py /path/to/atomloom
python3 check.py --oracle-only
```

The independent Python checker verifies exact rationals, exhaustive
2x2 signed payoff line-envelope witnesses, degeneracies and explicit
coalition outcomes. The oracle-only run does not invoke the native
library. See [precise finite model contracts](../../docs/finite-game-wave63.md).
