# Battery dispatch tradeoff research

Compare explicit discrete storage alternatives on the same supplied
demand, unit-price sequence and endpoint states. This is a synthetic
model, not energy-management advice, physical dispatch, forecast,
financial estimate, or claim of real savings.

[Open the laboratory](../examples/battery-dispatch-tradeoff-lab/README.md)
with one authored Loom bundle, portable JSON, five ready Studio
workspaces, expected JSON, and an independent brute oracle. Every
candidate is evaluated by the stock bounded exact battery operation;
the outer formula shows the individual fixed cost, operating witness,
feasibility, deterministic Pareto tradeoff and budget review shortlist.

No actual battery, tariff feed, utility, browser, external service or
purchase is invoked. No real data are supplied. All numerical examples
are artificial and represent generic integer units. The model assumes
unit efficiency, discrete states, fixed exogenous prices, no net export,
and idealized terminal state. It does not model battery chemistry,
safety, degradation, demand charges, market rules, efficiency losses,
capacity investment over a lifetime or regulatory constraints.

No option is automatically chosen or executed. Review rows are
candidates satisfying explicit budgets; ties and non-dominated
tradeoffs remain visible, and absent qualifying rows produce abstention.
