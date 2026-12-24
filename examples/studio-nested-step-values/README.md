# Synthetic nested step values

Open [workspace.json](workspace.json) in Studio. In the block editor
inspect `left_call` then `right_call`, and expand `exact_value` inside
the called definition `local.exact@1.0.0`. Both calls use the same
ordinary stock `integer.add@1.0.0` step, adding zero. Their respective
resolved inputs are `{"left":17,"right":0}` and
`{"left":-23,"right":0}`, giving 17 and −23. The same ID does not mean
the two occurrences share a result.

Use the nested-step diagnostic button described in
[Studio quickstart](../../docs/studio-quickstart-ru.md) to execute the
entry formula once and show only the selected step. Opening the
Workspace/definition itself does not execute anything. All inputs are
synthetic, editable integers. See [expected.json](expected.json).
The [shared CLI checker](../studio-quickstart-workspaces/check.py)
verifies the formula outputs, not the interactive UI.
