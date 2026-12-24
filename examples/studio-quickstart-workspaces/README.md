# Four synthetic Studio quickstart workspaces

These standalone example files correspond to the paths in
[Studio quickstart](../../docs/studio-quickstart-ru.md):

- [Two direct calls with exact values](../studio-nested-step-values/workspace.json)
- [Two PARALLEL named branches with int64 extremes](../studio-parallel-step-values/workspace.json)
- [Two typed rows in selected output next](../studio-selected-table/workspace.json)
- [Named-definition add/rewire exercise](../studio-named-output-edit/workspace.json)

All Workspaces directly embed the adjacent editable `flow.loom`
and `input.json` exact text. An equivalent portable formula and
independently constructed expected outputs accompany each example.
No user data, external sources, payment, actual service, or work
execution are included. The examples intentionally use stock pure
atoms and small synthetic values.

To compare native outputs with the independent reference and verify
both DSLs plus byte-pinned Workspace runs and malformed-input/stale-pin
refusals using a compatible trusted CLI:

```sh
python3 -B examples/studio-quickstart-workspaces/check.py /absolute/path/to/atomloom EXPECTED_CLI_SHA256
```

This checker deliberately does not assert browser rendering, visual mutation
or inspector API behavior. Those are separate Studio tests; users can
follow the interactive quickstart on their local instance.
