# Carry one output into the next Workspace

Start with a complete reviewed Studio Workspace for the next run. Its
sample already includes the new observations and a valid placeholder for
the one input to replace. Supply a separately reviewed result document
from the same plan. Use the raw JSON object printed by `run-workspace`,
not the surrounding Studio Preview response.

```sh
atomloom workspace-next next.workspace.json \
  --expect-workspace "$NEXT_SHA256" --expect-plan "$PLAN_SHA256" \
  --result prior-result.json --expect-result "$RESULT_SHA256" \
  --output next_snapshot --input previous
```

The command writes one new Workspace to stdout. It does not run the
formula, update a registry, overwrite either file, or schedule another
run. The editable formula string is preserved byte-for-byte; the sample
is emitted as compact JSON with only the selected input value replaced.
Both ports must have the same declared kind: records, object, or array.
The complete result must match the plan's declared output names and
types. Both inputs are bounded regular files, each up to 4 MiB; the
Workspace formula remains capped at 256 KiB and its sample at 512 KiB,
including after replacement.

The pins check byte identity and the compiled plan, not the result's
origin, freshness, or authenticity. Keep the output private; it contains
formula literals and sample values. Review it before saving to a new
file, opening it in Studio, or explicitly running another cycle.
