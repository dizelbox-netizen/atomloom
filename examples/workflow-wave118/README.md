# Editable synthetic workflow evidence and modeling lab

Load formula.loom or formula.json with input.json in Workspace then explicitly Preview. Edit declared DAG, modeled branch costs, retry evidence, checkpoint candidate, resource acquisition order, or symbolic expression. Eleven pure algorithms, no real workflow execution or queue change.

Baseline: minimum DAG trace edit cost1, branch min/max7/8, compensation order[1,3] residual[0,2], retry evidence flags after terminal/deadline, key K distinct effect IDs, checkpoint c replay cost0, premature then ready quorum, expression work7..16/wall7..10, resource model one terminal and one deadlock state[1,1], dependent projections equivalent, synthetic retry success3/4 expected work11/2. Compare expected.json.

Run `python3 -B check.py --oracle-only`; native dual DSL checker takes explicit CLI binary and verified SHA-256. Source-only draft, no native result claim. See docs/workflow-wave118.md.
