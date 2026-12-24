# Finite experimental-design workbench

Open formula.loom or formula.json in Workspace, Inspect the eleven independent
model steps, supply input.json, then explicitly Preview the pure formula.
The input is entirely synthetic. The outputs include exact crossover allocation,
information/rank and finite covariance evidence, complete declared intersection
masses, alpha recycling, and exact small urn and staged selection distributions.
These are finite arithmetic models, not real experimental recommendations,
statistical-significance conclusions, clinical or trading decisions.

Run `python3 check.py --oracle-only` to independently reproduce the exact
reference values and fixture. After reviewed native integration, run
`python3 check.py /path/to/exact/atomloom` to check both editable formula
representations and 114 finite positive/19 refusal vectors. Native verification
has not yet run on this source-only draft.
