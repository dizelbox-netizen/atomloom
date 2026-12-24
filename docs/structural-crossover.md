# Typed structural crossover (compile-only)

Generate one editable unscored formula by replacing a named atom in a reviewed
receiver with the dependency closure of an explicitly selected donor output.
This is structural recombination, not single-atom repair or parameter tuning.
No execution, model, external service, scoring, holdout access or promotion is
performed. Use independently authored validation and held-out cases later in
the existing [budgeted experiment](budgeted-scored-experiment-cli.md).

Both authored sources (flat `.loom` or portable schema-1 JSON), request bytes
and compiled parent plans must match independently retained SHA-256 pins. Both
contracts use the same explicit allowlist of registered pure, capability-free
operations. Every parent step must be reachable from an output; controls,
explicit dependencies and bundles are refused. Parents and final child have
at most 32 steps, each formula at most 256 KiB, request at most 32 KiB and
combined bytes at most 1 MiB. The compile-only operation checks cancellation
before/after synchronous compilation; it is not immediate interruption.

Request schema (all fields required): `schema:1`, `receiver_plan`, `donor_plan`,
`receiver_contract`, `donor_contract` (each the existing closed draft contract
`description,inputs,outputs,allow`), `target` (receiver step ID), `donor_output`
(donor output name, must reference a step), and `bindings` (closed mapping of
exactly the input names consumed by the donor closure to `inputs.NAME` or
`steps.ID` in the receiver). The kinds must match exactly. The target itself
or any downstream step cannot be a binding. The donor root's output kind
must equal the target's output kind. No implicit binding or type conversion.

Every imported ID is remapped: root takes receiver target ID; other donor
IDs in lexical order get the first available `cross_1`, `cross_2`, ... not
used by any original receiver node. The cloned steps retain donor authored
order at the target position; retained receiver steps keep original relative
order, all literal values and bindings. Former ancestors no longer reachable
from any output are pruned, not shared ancestors. Unrelated donor branches
are excluded. The child keeps receiver name and exact input/output interface.
Any output depending on the target can intentionally change; independent
branch structures remain untouched. This does not guarantee independent
outputs remain available at runtime: an added pure failure or exhausted
execution budget can prevent the whole formula from producing a result. The compiler must accept the resulting graph and
registered pure operation closure. Identical compiled plan is refused; distinct
plan identity does not imply distinct behavior or improvement.

```sh
atomloom structural-crossover receiver.loom --expect-receiver RECEIVER_SHA \
  --donor donor.loom --expect-donor DONOR_SHA \
  --request request.json --expect-request REQUEST_SHA --out child.json
```

The output file is published without replacement using the exact canonical
child JSON bytes. Cancellation is checked before publication; the final
filesystem link is not a cancellation-aware rollback transaction. A cancellation
racing publication can leave the completed child file. The stdout report includes the raw input/request and plan
pins, exact `formula_json` plus its SHA and plan SHA, donor→child `imported`
map, `bindings`, and sorted `retained`, `removed`, `excluded_donor` step IDs.
`removed` includes the original receiver target implementation even though this
ID is reused by the transplanted root. Status is `unscored_crossover`; no
execution/result claim. Do not include private data or credentials in a
formula. No automatic application installation or effect authorization.

See the [editable two-parent example](../examples/structural-crossover/README.md) and independent native arithmetic checker. Registered pure descriptors are a trust boundary, not a sandbox for hostile custom handlers.
