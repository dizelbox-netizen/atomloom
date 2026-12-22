"""Stock scored Lab acceptance; holdout is not opened during selection."""
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
import tempfile


HERE = Path(__file__).resolve().parent
CANDIDATES = {
    "persistent": "c6c20b53f985ab23585f364613e6db57278fa05a96b51f8dace04c9ee97bb8ba",
    "sensitive": "f7f10f4f32de63fa2d0a7a12e707840cd775148e58bb0ce3d3aff78fa19488fc",
}


def require(ok, message):
    if not ok:
        raise SystemExit(message)


def digest(raw):
    return sha256(raw).hexdigest()


def check(binary, scratch):
    def command(*args, code=None):
        result = subprocess.run([binary, *args], cwd=scratch, capture_output=True,
                                stdin=subprocess.DEVNULL, timeout=20, check=False)
        if code is not None:
            require(result.returncode == 1 and not result.stdout
                    and json.loads(result.stderr).get("code") == code, "Expected native refusal")
            return b""
        require(result.returncode == 0 and not result.stderr, "Native command failed")
        return result.stdout

    def compile_text(name, expected_pin):
        document = scratch / (name + ".json")
        raw = command("compile-text", HERE / (name + ".loom"))
        require(digest(raw) == expected_pin, "Compiled draft bytes differ from reviewed pin")
        document.write_bytes(raw)
        return document

    plan = HERE / "spec.json"
    spec = json.loads(plan.read_bytes())
    validation = HERE / "validation.json"
    scorer = compile_text("scorer", spec["scorer"]["sha256"])
    paths = {name: compile_text(name, pin) for name, pin in CANDIDATES.items()}
    flags = [value for name, path in paths.items()
             for value in ("--candidate", name, path, CANDIDATES[name])]
    artifact = scratch / "frozen.json"

    def selection(spec_path, validation_path, destination, code=None):
        return command("scored-experiment-select", spec_path, validation_path, "--scorer", scorer,
                       *flags, "--out", destination, code=code)

    # The predeclared candidate and oracle pins are available to selection.
    # The later series' file path and contents are not.
    selected = json.loads(selection(plan, validation, artifact))
    result = selected["selection"]
    require(result["status"] == "selected" and result["winner"] == "sensitive" and result["cases"] == 5,
            "Wrong frozen candidate")
    require({r["id"]: (r["total_score"], r["scored"], r["failed"]) for r in result["scores"]}
            == {"persistent": (41, 5, 0), "sensitive": (42, 5, 0)}, "Wrong validation scoring")
    pin = selected["artifact_sha256"]
    require(pin == digest(artifact.read_bytes()), "Wrong frozen artifact fingerprint")

    held = json.loads(command("scored-experiment-verify", artifact, pin, HERE / "holdout.json"))
    require(held["status"] == "not_passed" and held["winner"] == "sensitive"
            and held["cases"] == held["scored"] == 5 and held["failed"] == 0
            and held["total_score"] == 29 and held["holdout_sha256"] == spec["holdout_sha256"]
            and held["artifact_sha256"] == pin, "Frozen candidate did not fail independently as expected")

    # This read is separate from scoring/selection. It checks the hand oracle
    # against an explicit validation execution of both recognized formulas.
    calibration = json.loads(validation.read_bytes())
    predictions = {
        "sensitive": ["up", "up", "down", "none", "down"],
        "persistent": ["none", "none", "down", "none", "none"],
    }
    sample = scratch / "one.json"
    for name, want in predictions.items():
        got = []
        for case in calibration["cases"]:
            sample.write_text(json.dumps(case["input"]), encoding="utf-8")
            value = json.loads(command("run", paths[name], "--input", sample))
            got.append(value["direction"])
        require(got == want, "Validation prediction differs from independent labels/known oracle")

    # A matching file fingerprint is not a substitute for temporal separation.
    late = scratch / "late.json"
    calibration["cases"][0]["as_of_unix"] = spec["cutoff_unix"]
    late_raw = json.dumps(calibration).encode()
    late.write_bytes(late_raw)
    bad_spec = scratch / "late-spec.json"
    bad_spec.write_text(json.dumps({**spec, "validation_sha256": digest(late_raw)}), encoding="utf-8")
    never = scratch / "not-selected.json"
    selection(bad_spec, late, never, code="conflict")
    require(not never.exists(), "Invalid chronology published an artifact")
    command("scored-experiment-verify", artifact, "0" * 64, scratch / "absent.json", code="conflict")
    require(pin == digest(artifact.read_bytes()), "Verification or rejection rewrote frozen artifact")


if __name__ == "__main__":
    require(len(sys.argv) == 2, "usage: check.py /absolute/path/to/trusted/atomloom")
    tool = Path(sys.argv[1]).resolve(strict=True)
    with tempfile.TemporaryDirectory(prefix="atomloom-cumulative-drift-") as directory:
        check(tool, Path(directory))
    print("Drift Lab: weighted calibration 42/41 versus exact matches 3/5 and 4/5, frozen holdout 29 < 30; no retuning.")
