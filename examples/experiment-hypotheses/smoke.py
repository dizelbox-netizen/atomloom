"""Freeze one of three local hypotheses before opening the holdout."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile

here = Path(__file__).resolve().parent
cli = Path(sys.argv[1]).resolve(strict=True)


def digest(p):
    return hashlib.sha256(p.read_bytes()).hexdigest()


def run(*args, rejected=None):
    r = subprocess.run([cli, *args], capture_output=True, timeout=20)
    if rejected is not None:
        assert r.returncode == 1 and not r.stdout, r
        assert json.loads(r.stderr)["code"] == rejected, r.stderr
        return None
    assert r.returncode == 0 and not r.stderr, r.stderr
    return json.loads(r.stdout)


with tempfile.TemporaryDirectory(prefix="atomloom-experiment-") as tmp:
    root = Path(tmp)
    candidates = [(name, here / (name + ".loom.json")) for name in ("unchanged", "double", "add-one")]
    args = [a for name, path in candidates for a in ("--candidate", name, path, digest(path))]
    for label, expected, correct in (("pass", "passed", 3), ("shift", "not_passed", 1)):
        spec = here / f"spec-{label}.json"
        frozen = root / (label + ".json")
        select = ("experiment-select", spec, here / "validation.json", *args, "--out")
        made = run(*select, frozen)
        pin = made["artifact_sha256"]
        assert made["schema"] == 1 and pin == digest(frozen)
        report = made["selection"]
        assert report["status"] == "selected" and report["winner"] == "add-one"
        scores = {x["id"]: x["correct"] for x in report["scores"]}
        assert scores == {"unchanged": 0, "double": 1, "add-one": 3}
        run(*select, frozen, rejected="conflict")
        # A distinct holdout file was not supplied to selection.
        holdout = here / f"holdout-{label}.json"
        checked = run("experiment-verify", frozen, pin, holdout)
        assert checked["winner"] == "add-one" and checked["artifact_sha256"] == pin
        assert checked["status"] == expected and checked["cases"] == 3 and checked["correct"] == correct
        assert checked["wrong"] == 3-correct and checked["failed"] == 0
        assert checked["holdout_sha256"] == digest(holdout)
        run("experiment-verify", frozen, "0"*64, root / "absent.json", rejected="conflict")
        altered = root / "altered.json"
        altered.write_bytes(holdout.read_bytes()+b" ")
        run("experiment-verify", frozen, pin, altered, rejected="conflict")
        assert digest(frozen) == pin

print("Experiment Lab: three hypotheses, precommitted holdouts 3/3 and 1/3, frozen winner unchanged on failure.")
