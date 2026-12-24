# Synthetic parallel step values

Open [workspace.json](workspace.json) in Studio and inspect the
entry step `split`. Its named branches `main` and `source_b`
call distinct visible definitions, each containing the ordinary
`integer.add@1.0.0` atom at step `exact_value`.
The first uses the supplied low int64 value; the second uses high.
Both add zero, giving −9223372036854775808 and 9223372036854775807
respectively without conversion to floating point.

The nested-step diagnostic button executes the pure entry formula
once and shows just the selected branch occurrence. The example is
not a performance benchmark; timing cannot establish parallelism.
Inputs are synthetic, editable int64 values. Inspect
[expected.json](expected.json) or use the
[shared checker](../studio-quickstart-workspaces/check.py).
