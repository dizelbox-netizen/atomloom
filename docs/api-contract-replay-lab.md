# Saved API contract drift and replay Lab

In the Studio managed Gallery search for **Сравнить изменения API-контрактов
и ответов** (ID api-contract-replay-lab). Load the example, Inspect and expand
the evidence TRANSFORM child to review its atoms and bindings. Preview only
when ready. The Gallery loads original editable source and synthetic input;
it does not execute on load. The experimental minimal managed Gallery does
not include this default-roster item.

Alternatively import the exact Workspace in
[examples/api-contract-replay-lab](../examples/api-contract-replay-lab/README.md).
The example checks two saved OpenAPI 200 JSON scalar response contracts in
both directions and validates each supplied body against both. Eight
synthetic observations distinguish old-only, new-only, both and neither,
including wire-metadata mismatch evidence. No service connection or
compatibility beyond the supplied contract/sample is established.
Full offline checker and reproducible command are in the example README.
