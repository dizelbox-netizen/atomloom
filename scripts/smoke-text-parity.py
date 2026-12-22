"""Run a built AtomLoom CLI against equivalent synthetic JSON/text IF formulas."""
from copy import deepcopy
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory


TEXT = """loom 1;
formula parity;
input add: bool;
input left: int64;
input right: int64;
if chosen when $inputs.add then integer.add@1.0.0 else integer.multiply@1.0.0(
  left = $inputs.left, right = $inputs.right
);
output result = $steps.chosen;
"""
FORMULA = {
    "schema": 1, "name": "parity", "inputs": {"add": "bool", "left": "int64", "right": "int64"},
    "steps": [{
        "id": "chosen", "use": "integer.add@1.0.0",
        "control": {"op": "if", "cases": {"else": "integer.multiply@1.0.0"}},
        "with": {"when": {"ref": "inputs.add"}, "left": {"ref": "inputs.left"},
                 "right": {"ref": "inputs.right"}},
    }],
    "outputs": {"result": {"ref": "steps.chosen"}},
}


def require(condition, reason):
    if not condition:
        raise SystemExit(reason)


def smoke(cli, scratch):
    def call(*args, error=None):
        run = subprocess.run([cli, *args], capture_output=True, timeout=20)
        if error is not None:
            require(run.returncode == 1 and not run.stdout, "Rejection wrote output or exited incorrectly")
            detail = json.loads(run.stderr)
            require(detail["code"] == error, f"Expected {error}, got {detail}")
            return detail
        require(run.returncode == 0 and not run.stderr, f"{args[0]} failed: {run.stderr!r}")
        return run.stdout

    def script(name, text):
        path = scratch / (name + ".loom")
        path.write_text(text, encoding="utf-8")
        return path

    def document(name, value):
        path = scratch / (name + ".json")
        path.write_text(json.dumps(value, ensure_ascii=False), encoding="utf-8")
        return path

    authored = document("authored", FORMULA)
    text = script("text", TEXT)
    generated = scratch / "generated.json"
    generated.write_bytes(call("compile-text", text))
    baseline = json.loads(call("validate", authored))
    require(baseline["valid"] is True and len(baseline["hash"]) == 64, "No validated plan hash")
    require(json.loads(call("validate", generated)) == baseline, "Text/JSON plan hashes differ")

    def run_both(json_source, text_source, supplied, error=None):
        return (
            call("run", json_source, "--input", supplied, error=error),
            call("run-text", text_source, "--input", supplied, error=error),
        )

    maximum = (1 << 63) - 1
    minimum = -(1 << 63)
    for name, add, low, high, expected in (
        ("maximum", True, maximum, 0, maximum),
        ("minimum", False, minimum, 1, minimum),
    ):
        supplied = document(name, {"add": add, "left": low, "right": high})
        raw_a, raw_b = run_both(authored, text, supplied)
        result = json.loads(raw_a)
        require(raw_a == raw_b and result == {"result": expected} and type(result["result"]) is int,
                f"Cross-format {name} did not preserve exact int64 output")

    choose_good = document("choose-good", {"add": True, "left": 3, "right": 2})
    for name, branch, code in (
        ("unknown-branch", "integer.multiply@9.0.0", "invalid_version"),
        ("wrong-branch", "text.trim@1.0.0", "invalid_input"),
    ):
        changed = deepcopy(FORMULA)
        changed["steps"][0]["control"]["cases"]["else"] = branch
        js = document(name, changed)
        txt = script(name, TEXT.replace("integer.multiply@1.0.0", branch))
        json_error, text_error = run_both(js, txt, choose_good, error=code)
        require(json_error == text_error and json_error.get("stage") == "compile"
                and json_error.get("node", "").split(".")[0] == "chosen",
                f"Branch rejection did not name the same plan step: {json_error} vs {text_error}")

    for name, values in (
        ("wrong-bool", {"add": 1, "left": 3, "right": 2}),
        ("runtime-overflow", {"add": True, "left": maximum, "right": 1}),
    ):
        run_both(authored, text, document(name, values), error="invalid_input")

    print("Text/JSON parity: same IF plan hash, exact int64 results, matching version/type/overflow rejections.")


if __name__ == "__main__":
    with TemporaryDirectory(prefix="atomloom-text-parity-") as root:
        smoke(Path(sys.argv[1]).resolve(strict=True), Path(root))
