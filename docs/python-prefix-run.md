# Pause and resume a pure formula in Python

`AsyncEngine.run_prefix` groups existing [pure-prefix-v1](pure-prefix-wire.md)
commands under one deadline. Choose how many top-level steps to advance on
each call. You can close the client between calls and resume from the private
store in a new Python process.

Use Python 3.10 or newer on macOS, Linux or FreeBSD with a trusted local
AtomLoom CLI and the [Python SDK](../python/README.md). This profile accepts
a flat schema-1 JSON formula with pure operations. For a text bundle or
custom worker budgets, use the [file-based checkpoint API](../python/README.md#owner-local-pure-checkpoints).

## Save a result and resume in a fresh client

From the repository root, build the CLI and expose the SDK to Python.

```sh
go build -o /tmp/atomloom ./cmd/atomloom
export PYTHONPATH="$PWD/python"
```

The following example adds one twice. The first call commits the first
addition and stops. The second call takes the next revision and finishes.
The example uses a temporary store so it cleans up after itself. For a real
restart, choose a durable, private directory owned by the host.

```python
import asyncio
import tempfile
from pathlib import Path

from atomloom import AsyncEngine

BINARY = "/tmp/atomloom"
PLAN = "54d3ffd9433a403be2754ae56596eb8c0014011e4fe702f59eeef1329aa61e27"
FORMULA = {
    "schema": 1, "name": "prefix-visit", "inputs": {"n": "int64"},
    "steps": [
        {"id": "first", "use": "integer.add@1.0.0",
         "with": {"left": {"ref": "inputs.n"}, "right": {"value": 1}}},
        {"id": "last", "use": "integer.add@1.0.0",
         "with": {"left": {"ref": "steps.first"}, "right": {"value": 1}}},
    ],
    "outputs": {"result": {"ref": "steps.last"}},
}


async def main():
    with tempfile.TemporaryDirectory() as tmp:
        store = Path(tmp) / "private"
        first = await AsyncEngine(BINARY).run_prefix(
            store, "addition", FORMULA, {"n": 40}, expect_plan=PLAN,
            revision=0, max_advances=1, timeout=10,
        )
        saved = first["checkpoint"]
        print(saved["completed"], saved["revision"])  # 1 2

        final = await AsyncEngine(BINARY).run_prefix(
            store, "addition", FORMULA, expect_plan=PLAN,
            revision=saved["revision"], timeout=10,
        )
        print(final["outputs"])  # {'result': 42}


asyncio.run(main())
```

The host chooses the store, run ID and reviewed plan hash. Keep a separate
store for this profile. A plan hash identifies the compiled plan, while
the host remains responsible for the identity of the executable and store.
The sample pin covers the formula above. If you change the formula, inspect
the new plan before accepting a replacement pin.

## Choose a stopping point

- Supply `revision=0` and a mapping of inputs to create a new run. Starting
  saves the inputs. With `max_advances=0`, this is the only write.
- Supply a positive revision and omit inputs to continue an existing run.
  The SDK reads the checkpoint first. A stale revision or different pin
  raises `EngineError("conflict")`. A missing run never triggers a start.
- `max_advances` is an integer from 0 to 128, with 128 as the default.
  Each successful advance commits one top-level step. A formula with zero
  steps still requires one advance to commit the final output.
- The return value always contains `checkpoint`. Only a completed run
  includes `outputs`. Calling with the exact completed revision rechecks
  the supplied formula and retrieves those outputs using read-only commands.

## Handle a timeout, cancellation or lost response

`timeout` covers the entire call, including queue waits and child processes.
It defaults to 30 seconds and accepts positive durations up to 300 seconds.
The engine's per-command and queue timeouts also apply. The SDK waits for
child cleanup before it returns a timeout or propagates `asyncio.CancelledError`.
Cleanup can extend beyond the deadline.

No write is retried. If a reply is lost, a command may already have committed.
Read `await client.checkpoint_status(store, run_id)` and check the returned
`plan_sha256` against the reviewed pin. After deciding to continue, pass the
observed revision to `run_prefix` without inputs. For a missing checkpoint,
investigate the store and run ID before explicitly starting a new run.
Uncommitted pure work can run again after a restart. This API never dispatches
external effects.
