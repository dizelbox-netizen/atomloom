"""Compare the Python SDK with run-text and optionally resume after the join."""

import argparse
import json
from pathlib import Path
import subprocess
import tempfile

from atomloom import Engine

HERE = Path(__file__).resolve().parent
FLOW = HERE / "flow.loom"


def resume_after_join(binary, inputs, plan_hash):
    with tempfile.TemporaryDirectory(prefix="atomloom-quotes-") as tmp:
        store = Path(tmp) / "store"
        engine = Engine(binary)
        status = engine.checkpoint_start(
            store, "shipping", FLOW, inputs, expect_plan=plan_hash,
            steps=100, bytes=65536, retries=2, timeout_ms=4000, workers=2,
        )
        # The count and the entire parallel join are two top-level steps.
        for _ in range(2):
            status = engine.checkpoint_advance(
                store, "shipping", FLOW, expect_plan=plan_hash, revision=status["revision"],
            )

        # A fresh client needs the store and the same plan, but no input file.
        restarted = Engine(binary)
        saved = restarted.checkpoint_status(store, "shipping")
        if saved != status or saved["completed"] != 2 or saved["done"]:
            raise RuntimeError("Expected a saved join with two pending outputs")
        while not saved["done"]:
            saved = restarted.checkpoint_advance(
                store, "shipping", FLOW, expect_plan=plan_hash, revision=saved["revision"],
            )
        return restarted.checkpoint_result(store, "shipping")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path, help="Path to the local AtomLoom CLI")
    parser.add_argument("--input", type=Path, default=HERE / "input.json")
    parser.add_argument("--resume", action="store_true", help="Also check the two-worker checkpoint run")
    args = parser.parse_args()
    binary = args.binary.resolve(strict=True)
    engine = Engine(binary)
    compiled = engine.compile_text(FLOW.read_text(encoding="utf-8"))
    inputs = json.loads(args.input.read_bytes())
    # Keep all three definitions alongside the entry so nested calls resolve.
    result = engine.run(compiled["formula"], inputs)

    cli = subprocess.run(
        [binary, "run-text", FLOW, "--input", args.input.resolve()],
        stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, check=True, timeout=15,
    )
    if result != json.loads(cli.stdout):
        raise RuntimeError("The Python and run-text results differ")
    if args.resume and result != resume_after_join(binary, args.input, compiled["plan_hash"]):
        raise RuntimeError("The resumed result differs from the clean run")
    print(json.dumps(result, sort_keys=True, separators=(",", ":")))


if __name__ == "__main__":
    main()
