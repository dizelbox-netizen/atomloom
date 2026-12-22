"""Independent audit of which fixed historical decisions change across archives."""
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent


def oracle(decisions, releases, age):
    rows = []
    for decision in decisions:
        time = decision["decision_at"]
        usable = [r for r in releases if r["series"] == decision["series"]
                  and r["observed_at"] <= r["published_at"] <= time
                  and time - r["observed_at"] <= age]
        release = max(usable, key=lambda r: (r["observed_at"], r["published_at"]), default=None)
        rows.append({**{field: decision[field] for field in ("id", "series", "decision_at")},
                     "release": release})
    return rows


def expected(fixture):
    old = oracle(fixture["decisions"], fixture["original_releases"], fixture["max_age"])
    new = oracle(fixture["decisions"], fixture["updated_releases"], fixture["max_age"])
    return {"original": old, "updated": new, "changed": [
        {"id": before["id"], "before": before, "after": after}
        for before, after in zip(old, new) if before != after
    ]}


def verify(cli, work):
    flow, sample = HERE / "flow.loom", HERE / "input.json"
    f = json.loads(sample.read_bytes())
    def native(*args, reject=None):
        r = subprocess.run([cli, *args], capture_output=True, timeout=10)
        if reject:
            if r.returncode != 1 or r.stdout or json.loads(r.stderr)["code"] != reject:
                raise SystemExit("Expected safe native refusal")
        elif r.returncode or r.stderr:
            raise SystemExit("Unexpected native failure")
        return r.stdout
    raw = native("run-text", flow, "--input", sample)
    result = json.loads(raw)
    if result != expected(f) or result != json.loads((HERE / "expected.json").read_bytes()):
        raise SystemExit("Independent per-decision oracle differs")
    by_id = {r["id"]: r for r in result["changed"]}
    if list(by_id) != ["before_future", "at_revision", "at_backfill", "at_future", "last_fresh"]:
        raise SystemExit("Unexpected evidence changes/order")
    at_revision = by_id["at_revision"]
    if not (at_revision["before"]["release"]["value"] == at_revision["after"]["release"]["value"] == 7
            and at_revision["before"]["release"]["source_id"] == "A-first"
            and at_revision["after"]["release"]["source_id"] == "A-corrected"
            and by_id["at_backfill"]["before"]["release"] is None
            and by_id["at_backfill"]["after"]["release"]["source_id"] == "B-backfill"):
        raise SystemExit("Value-stable revision or backfill evidence differs")
    compiled = work / "portable.json"
    compiled.write_bytes(native("compile-text", flow))
    if raw != native("run", compiled, "--input", sample):
        raise SystemExit("Text/portable audit differs")
    other = work / "case.json"
    def run_case(value, reject=None):
        other.write_text(json.dumps(value))
        r = native("run-text", flow, "--input", other, reject=reject)
        return None if reject else json.loads(r)
    # Isolate the candidate published at tick 150: unchanged at 149 even though
    # its observation tick is 130; published exactly at 150 becomes eligible.
    later = next(r for r in f["updated_releases"] if r["source_id"] == "A-later")
    future_only = {**f, "updated_releases": [later, *f["original_releases"]]}
    replay = run_case(future_only)
    if replay != expected(future_only) or [r["id"] for r in replay["changed"]] != ["at_future", "last_fresh"]:
        raise SystemExit("Future availability isolation differs")
    # Reordered but identical evidence is separately unchanged at every cutoff.
    same = {**f, "updated_releases": list(reversed(f["original_releases"]))}
    identical = run_case(same)
    if identical != expected(same) or identical["changed"]:
        raise SystemExit("Identical evidence should not create edits")
    run_case({**f, "updated_releases": [later, later]}, reject="conflict")
    run_case({**f, "updated_releases": [{**later, "published_at": 129}]}, reject="invalid_input")


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    with TemporaryDirectory(prefix="atomloom-archive-impact-") as tmp:
        verify(Path(sys.argv[1]).resolve(strict=True), Path(tmp))
    print("Archive impact audit: exact published boundary, older backfill and value-stable provenance change.")
