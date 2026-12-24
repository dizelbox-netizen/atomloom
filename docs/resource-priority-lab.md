# Research example: multi-resource priority laboratory

See [resource-priority-lab](../examples/resource-priority-lab/README.md)
for the editable formula, equivalent JSON, synthetic fixture, independent
scheduler oracle, bilingual guide and ready-to-import Studio Workspace.

The Gallery card **Лаборатория приоритетов ресурсов** loads the exact same
source and inputs into the editor, without executing, reserving or dispatching
anything. Inspect the typed plan and manually run its pure Preview. The model
compares two explicit orders of identical requests over explicit resource/tick
capacity; returns selected intervals, all-or-none usage bundles, capacity
slack, exact resource utilization pairs and placed/unplaced counts. It chooses
the greater placement count or abstains on ties. No claim of global optimum,
real capacity availability, stochastic validity or actual execution.
