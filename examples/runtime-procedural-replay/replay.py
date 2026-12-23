"""Record pure symbolic calls made by a fixed synthetic procedure and replay its reviewed draft."""

from __future__ import annotations

from dataclasses import dataclass
import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys
from tempfile import TemporaryDirectory
from types import MappingProxyType
from typing import Any

import atomloom
from atomloom import Engine, EngineError


ROOT = Path(__file__).resolve().parent
PORTS = MappingProxyType({"before": "money", "after": "money", "units": "int64"})
SUBTRACT = "money.subtract@1.0.0"
MULTIPLY = "money.multiply@1.0.0"
SIGNATURES = MappingProxyType({
    SUBTRACT: MappingProxyType({"left": "money", "right": "money"}),
    MULTIPLY: MappingProxyType({"amount": "money", "factor": "int64"}),
})
VARIANTS = MappingProxyType({"forward": ("before", "after"), "swapped": ("after", "before")})


class ProofRejected(RuntimeError):
    pass


def require(condition: bool, reason: str) -> None:
    if not condition:
        raise ProofRejected(reason)


def int64(value: Any) -> bool:
    return type(value) is int and -(1 << 63) <= value < 1 << 63


def money(value: Any) -> bool:
    return (isinstance(value, dict) and set(value) == {"currency", "minor"}
            and isinstance(value["currency"], str)
            and re.fullmatch(r"[A-Z]{3}", value["currency"]) is not None
            and int64(value["minor"]))


def read_case_file(name: str, *, source: bool = False) -> list[dict[str, Any]]:
    rows = json.loads((ROOT / name).read_bytes())
    keys = {"case_id", "family", "input", "expected"} | ({"variant"} if source else set())
    require(isinstance(rows, list) and 2 <= len(rows) <= 8, "bad case-list shape")
    for row in rows:
        require(isinstance(row, dict) and set(row) == keys, "bad case shape")
        require(all(isinstance(row[k], str) and 1 <= len(row[k]) <= 64 for k in ("case_id", "family")),
                "bad case metadata")
        data, expected = row["input"], row["expected"]
        require(isinstance(data, dict) and set(data) == set(PORTS)
                and money(data["before"]) and money(data["after"]) and int64(data["units"]),
                "bad typed inputs")
        require(isinstance(expected, dict) and set(expected) == {"adjusted"} and money(expected["adjusted"]),
                "bad typed oracle")
        if source:
            require(isinstance(row["variant"], str) and row["variant"] in VARIANTS, "unreviewed route")
    return rows


def enforce_disjoint(*splits: list[dict[str, Any]]) -> None:
    # Compare complete, exact typed inputs within this synthetic fixture. The
    # native symbolic trace artifact has only source IDs/families, not values.
    seen_ids, seen_families, seen_inputs = set(), set(), set()
    for split in splits:
        for row in split:
            identity = row["case_id"]
            family = row["family"]
            data = json.dumps(row["input"], sort_keys=True, separators=(",", ":"), allow_nan=False)
            require(identity not in seen_ids and family not in seen_families and data not in seen_inputs,
                    "fixture split overlap")
            seen_ids.add(identity)
            seen_families.add(family)
            seen_inputs.add(data)


@dataclass(frozen=True)
class Handle:
    ref: str
    kind: str
    value: Any


class Recorder:
    """Only two exact operations are runnable; explicit handles carry lineage."""

    def __init__(self, engine: Engine):
        self.engine = engine
        self.steps: list[dict[str, Any]] = []

    def call(self, key: str, args: dict[str, Handle]) -> Handle:
        signature = SIGNATURES.get(key)
        require(signature is not None and set(args) == set(signature), "unreviewed call signature")
        require(all(args[name].kind == kind for name, kind in signature.items()), "bad handle type")
        # This standalone one-step formula executes the atom via the installed
        # SDK and the built native CLI. The trace is recorded only after success.
        formula = {
            "schema": 1, "name": "synthetic_atom_call", "inputs": dict(signature),
            "steps": [{"id": "call", "use": key,
                       "with": {name: {"ref": "inputs." + name} for name in signature}}],
            "outputs": {"value": {"ref": "steps.call"}},
        }
        result = self.engine.run(formula, {name: args[name].value for name in signature})
        require(isinstance(result, dict) and set(result) == {"value"} and money(result["value"]),
                "native atom returned the wrong type")
        step = "call_" + str(len(self.steps) + 1)
        self.steps.append({"id": step, "use": key, "bindings": {name: args[name].ref for name in signature}})
        return Handle("steps." + step, "money", result["value"])


def execute_source(engine: Engine, row: dict[str, Any]) -> tuple[dict[str, Any], dict[str, Any]]:
    left, right = VARIANTS[row["variant"]]
    refs = {name: Handle("inputs." + name, kind, row["input"][name]) for name, kind in PORTS.items()}
    capture = Recorder(engine)
    difference = capture.call(SUBTRACT, {"left": refs[left], "right": refs[right]})
    adjusted = capture.call(MULTIPLY, {"amount": difference, "factor": refs["units"]})
    trace = {"case_id": row["case_id"], "family": row["family"], "steps": capture.steps,
             "outputs": {"adjusted": adjusted.ref}}
    return trace, {"adjusted": adjusted.value}


def write_json(work: Path, name: str, data: Any) -> Path:
    path = work / name
    path.write_text(json.dumps(data, ensure_ascii=False, separators=(",", ":"), allow_nan=False),
                    encoding="utf-8")
    return path


def native(binary: Path, command: str, *args: Path | str, rejection: str | None = None) -> Any:
    proc = subprocess.run([binary, command, *args], stdin=subprocess.DEVNULL,
                          capture_output=True, check=False, timeout=15)
    if rejection is not None:
        require(proc.returncode == 1 and not proc.stdout and json.loads(proc.stderr)["code"] == rejection,
                "native negative acceptance returned wrong verdict")
        return None
    require(proc.returncode == 0 and not proc.stderr, "native evidence command rejected")
    return json.loads(proc.stdout)


def run(binary: Path, work: Path) -> dict[str, Any]:
    # Fixed independent reviewer fixture, not selected from ranking output.
    review = json.loads((ROOT / "review.json").read_bytes())
    reviewed_formula = json.loads((ROOT / "reviewed-formula.json").read_bytes())
    require(set(review) == {"plan_sha256", "fixture_variant", "fresh_sha256", "workspace_sample_sha256"}
            and all(isinstance(review[key], str) and re.fullmatch(r"[0-9a-f]{64}", review[key])
                    for key in ("plan_sha256", "fresh_sha256", "workspace_sample_sha256"))
            and review["fixture_variant"] in VARIANTS, "missing explicit fixture review")
    engine = Engine(binary)
    require(engine.validate(reviewed_formula) == {"valid": True, "hash": review["plan_sha256"]},
            "independently reviewed plan hash did not match")

    source = read_case_file("source.json", source=True)
    calibration = read_case_file("calibration.json")
    enforce_disjoint(source, calibration)
    # Prove that renaming a source case cannot make its input fresh in this
    # fixture. No checks or learning calls take place on this negative replay.
    reused = dict(source[0], case_id="renamed-source", family="renamed-family")
    try:
        enforce_disjoint(source, [reused])
    except ProofRejected:
        pass
    else:
        raise ProofRejected("renamed input replay was not detected")

    successful: list[tuple[str, dict[str, Any]]] = []
    failed_outcome = 0
    for row in source:
        trace, result = execute_source(engine, row)
        if result != row["expected"]:
            # A well-typed native result is not a successful business outcome.
            # Do not pass this trace to worklist or freeze, even as metadata.
            require(row["variant"] == "swapped" and row["input"]["before"] != row["input"]["after"]
                    and result["adjusted"]["minor"] == -22 and row["expected"]["adjusted"]["minor"] == 22,
                    "unexpected synthetic oracle mismatch")
            failed_outcome += 1
            continue
        successful.append((row["variant"], trace))
    require(len(source) == 5 and len(successful) == 4 and failed_outcome == 1,
            "expected four business-successful runs after five completed native paths")
    other = [trace for variant, trace in successful if variant != review["fixture_variant"]]
    require(len(other) == 1 and other[0]["steps"][0]["bindings"] == {
        "left": "inputs.after", "right": "inputs.before",
    }, "equal input values erased reversed provenance")
    contract = write_json(work, "contract.json", {
        "description": "Fixed synthetic amount adjustment",
        "inputs": dict(PORTS), "outputs": {"adjusted": "money"}, "allow": list(SIGNATURES),
    })
    options = write_json(work, "options.json", {"min_cases": 3, "min_families": 3, "max_results": 4})
    observations = write_json(work, "observations.json", [
        {"outcome": "succeeded", "trace": trace} for _, trace in successful
    ])
    worklist = native(binary, "review-traces", contract, observations, options)
    require(isinstance(worklist, list) and len(worklist) == 1, "wrong worklist support")
    candidate = worklist[0]
    require(candidate == {"status": "review_only", "plan_hash": review["plan_sha256"],
                          "case_count": 3, "family_count": 3, "document": reviewed_formula},
            "learned symbolic procedure did not match the explicit review")
    # Keep group membership local; no attempt to recover case labels from the
    # detached worklist. Freeze only the reviewed fixture variant's successes.
    selected = [trace for variant, trace in successful if variant == review["fixture_variant"]]
    require(len(selected) == 3 and len({row["family"] for row in selected}) == 3, "wrong chosen group")
    traces = write_json(work, "reviewed-traces.json", selected)
    checks = write_json(work, "calibration.json", calibration)
    # Bind precisely the successful selected source inputs, not the failed
    # or unsupported variant. This is declared source provenance, not proof
    # of execution in a generic artifact; the runner observed these calls.
    selected_ids = {trace["case_id"] for trace in selected}
    bound_source = write_json(work, "bound-source.json", [
        {key: row[key] for key in ("case_id", "family", "input", "expected")}
        for row in source if row["case_id"] in selected_ids
    ])
    artifact = work / "pinned-reference.json"
    frozen = native(binary, "freeze-reference-draft", contract, traces, checks,
                    "--out", artifact, "--source-cases", bound_source)
    pin = hashlib.sha256(artifact.read_bytes()).hexdigest()
    require(frozen == {"status": "frozen_draft", "sha256": pin, "checks": len(calibration)},
            "checked freeze did not match artifact pin")
    require(json.loads(artifact.read_bytes())["plan_sha256"] == review["plan_sha256"],
            "freeze did not preserve the reviewed plan")

    # The fresh file is not opened by this runner until after the freeze.
    fresh = read_case_file("fresh.json")
    enforce_disjoint(source, calibration, fresh)
    # One handoff admits the exact source-bound artifact and plan, checks
    # the separately pinned fresh oracle, then validates the separately
    # pinned editor sample without executing it.
    workspace = native(binary, "reference-draft-workspace", artifact, pin,
                       ROOT / "fresh.json", review["fresh_sha256"],
                       ROOT / "workspace-sample.json", review["workspace_sample_sha256"],
                       "--expect-plan", review["plan_sha256"])
    require(set(workspace) == {"format", "version", "formula", "inputs"}
            and workspace["format"] == "atomloom.studio.workspace" and workspace["version"] == 1
            and json.loads(workspace["formula"]) == reviewed_formula
            and workspace["inputs"] == (ROOT / "workspace-sample.json").read_text(),
            "verified workspace did not preserve the reviewed plan and typed sample")
    workspace_path = write_json(work, "verified-workspace.json", workspace)
    workspace_pin = hashlib.sha256(workspace_path.read_bytes()).hexdigest()
    workspace_contract = native(binary, "check-workspace", workspace_path, "--expect-workspace", workspace_pin)
    require(workspace_contract["plan_hash"] == review["plan_sha256"],
            "workspace compile-only import changed the reviewed plan")
    candidate_document = candidate["document"]
    for row in fresh:
        result = engine.run(candidate_document, row["input"])
        require(result == row["expected"] and money(result["adjusted"]),
                "independent installed-wheel replay changed the exact result")
    wrong = [dict(row) for row in fresh]
    original = wrong[0]["expected"]["adjusted"]
    wrong[0]["expected"] = {"adjusted": dict(original, minor=original["minor"] - 1)}
    wrong_path = write_json(work, "wrong-fresh.json", wrong)
    native(binary, "reference-draft-workspace", artifact, pin, wrong_path,
           hashlib.sha256(wrong_path.read_bytes()).hexdigest(),
           ROOT / "workspace-sample.json", review["workspace_sample_sha256"],
           "--expect-plan", review["plan_sha256"], rejection="invalid_input")
    return {"status": "reviewed_local_draft", "completed_native_paths": len(source),
            "failed_business_outcomes_omitted": failed_outcome, "insufficient_support_groups": len(other),
            "reviewed_source_families": len(selected), "calibration_cases": len(calibration),
            "independent_fresh_cases": len(fresh), "wrong_fresh_rejected": True,
            "workspace_checked_without_sample_execution": True, "plan_sha256": review["plan_sha256"]}


def main() -> int:
    if len(sys.argv) != 2:
        print("usage: replay.py ABSOLUTE_NATIVE_ATOMLOOM_BINARY", file=sys.stderr)
        return 2
    binary = Path(sys.argv[1])
    try:
        require(binary.is_absolute() and binary.is_file(), "native binary path must be explicit")
        module = Path(atomloom.__file__).resolve()
        require(module.is_relative_to(Path(sys.prefix).resolve()) and "site-packages" in module.parts
                and sys.prefix != sys.base_prefix, "use the installed wheel in an off-tree virtual environment")
        with TemporaryDirectory(prefix="atomloom-procedural-replay-") as tmp:
            print(json.dumps(run(binary, Path(tmp)), sort_keys=True))
    except (ProofRejected, EngineError, OSError, subprocess.TimeoutExpired, ValueError) as exc:
        reason = str(exc) if isinstance(exc, ProofRejected) else type(exc).__name__
        print(json.dumps({"status": "rejected", "reason": reason}), file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
