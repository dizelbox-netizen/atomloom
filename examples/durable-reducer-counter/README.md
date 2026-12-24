# Durable counter reducer

This editable formula uses four native pure atoms. The initial object has
count zero; the first request adds two, and the second adds three. The exact
committed result sequence is 2, 5. Re-submitting the first accepted request
with the same ID and exact original bytes returns the original result 2,
not a new count and not the current count 5.

Compile either `flow.loom` or `flow.loom.json` against the stock pure
registry. The embedding profile in [durable reducer](../../docs/durable-reducer.md)
accepts the compiled plan, its reviewed hash, the exact initial file bytes
with their SHA-256 and a dedicated Store. Call `Apply` with distinct
caller-assigned IDs and the exact bytes of the request files. For an explicit local HTTP process, see [native HTTP CLI](../../docs/durable-reducer-http.md).
For editing and preparing exact launch files without starting it, see
[Studio durable application](../../docs/studio-durable-reducer.md).
