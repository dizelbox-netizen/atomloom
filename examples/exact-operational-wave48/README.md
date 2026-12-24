# Exact operational planning wave 48 — draft example

A single typed editable formula and equivalent portable JSON exercise
four pure planning atoms over synthetic data:
shared-capacity commodity routes, nonoverlapping interval assignment,
single-edge-resilient topology augmentation, and capacity-constrained
tree partitioning. The corresponding Studio Workspace embeds exactly
the authored source and input values.

Import the Workspace into a compatible Studio to inspect all atoms;
explicit preview is pure and does not contact any provider or execute
real work. The independent expected outputs for these artificial inputs
are route cost 10, interval assignment cost 9, augmentation cost 5,
tree cut cost 5. These are calculations, not real reliability,
transport, workforce or service evidence.

From this directory, after the four atoms have been centrally built
and verified:

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input.json
python3 -B check.py /absolute/path/to/atomloom EXPECTED_CLI_SHA256
```

The independent checker runs both DSLs, validates semantic compile
parity, and exercises a byte-pinned Workspace with stale-pin refusals.
See [typed contracts and model boundaries](../../docs/exact-operational-wave48.md).
This donor is source-only until the separate native acceptance gate.
