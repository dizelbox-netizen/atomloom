"""Check the reference-draft CLI end to end using public synthetic fixtures."""
import json
from pathlib import Path
import subprocess
import sys


def load(path):
    return json.loads(path.read_text(encoding="utf-8"))


def require(condition, message):
    if not condition:
        raise SystemExit(message)


def main():
    cli, fixtures, work = map(Path, sys.argv[1:])

    def write(name, value):
        path = work / name
        path.write_text(json.dumps(value, ensure_ascii=False), encoding="utf-8")
        return path

    def cli_json(*args, rejection=None):
        run = subprocess.run([cli, *args], capture_output=True, timeout=20)
        if rejection:
            require(run.returncode == 1 and not run.stdout, "Rejected case emitted a draft")
            require(json.loads(run.stderr)["code"] == rejection, "Wrong rejection code")
            return None
        require(not run.returncode and not run.stderr, f"{args[0]} failed: {run.stderr!r}")
        return json.loads(run.stdout)

    contract = fixtures / "contract.json"
    original = fixtures / "traces.json"
    holdout = fixtures / "holdout.json"
    cases = load(holdout)
    draft = cli_json("infer-trace-draft", contract, original, holdout)
    require(draft["status"] == "draft" and draft["cases"] == len(cases) == 3,
            "CLI did not produce an unpromoted three-case draft")
    traces = load(original)
    for index, trace in enumerate(traces):
        renames = {step["id"]: f"renamed_{index}_{pos}"
                   for pos, step in enumerate(trace["steps"])}

        def rename_refs(bindings):
            for port, ref in bindings.items():
                if ref.startswith("steps."):
                    bindings[port] = "steps." + renames[ref.removeprefix("steps.")]

        for step in trace["steps"]:
            step["id"] = renames[step["id"]]
            rename_refs(step["bindings"])
        rename_refs(trace["outputs"])
    renamed = write("renamed-traces.json", traces)
    require(cli_json("infer-trace-draft", contract, renamed, holdout) == draft,
            "Renaming trace-local steps changed the canonical draft")

    formula = write("draft.json", draft["document"])
    require(cli_json("validate", formula) == {"valid": True, "hash": draft["plan_hash"]},
            "The emitted formula did not validate with the reported plan hash")
    for index, case in enumerate(cases):
        supplied = write(f"inputs-{index}.json", case["input"])
        require(cli_json("run", formula, "--input", supplied) == case["expected"],
                f"The emitted formula returned a wrong result for case {index + 1}")

    cases[0]["expected"]["count"] += 1
    bad = write("wrong-holdout.json", cases)
    cli_json("infer-trace-draft", contract, original, bad, rejection="invalid_input")
    artifact, renamed_artifact = work / "frozen.json", work / "frozen-renamed.json"
    freeze = cli_json("freeze-reference-draft", contract, original, holdout, "--out", artifact)
    require(freeze["status"] == "frozen_draft" and freeze["checks"] == 3,
            "CLI did not freeze the checked reference draft")
    require(cli_json("freeze-reference-draft", contract, renamed, holdout, "--out",
                     renamed_artifact) == freeze and artifact.read_bytes() == renamed_artifact.read_bytes(),
            "Verified frozen artifact changed after step renaming")
    pin = freeze["sha256"]
    fresh = fixtures / "fresh.json"
    require(cli_json("verify-reference-draft", artifact, pin, fresh) ==
            {"status": "draft", "sha256": pin, "plan_hash": draft["plan_hash"], "cases": 2},
            "Frozen draft failed independent fresh cases")
    cli_json("verify-reference-draft", artifact, pin, holdout, rejection="conflict")
    renamed_artifact.write_bytes(artifact.read_bytes() + b" ")
    cli_json("verify-reference-draft", renamed_artifact, pin, fresh, rejection="conflict")
    print("Reference draft: 3/3 CLI holdouts, deterministic freeze, 2/2 fresh; reuse/tamper rejected.")


if __name__ == "__main__":
    main()
