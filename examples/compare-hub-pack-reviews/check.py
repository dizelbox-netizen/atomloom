"""Compare real native-generated synthetic pack review receipts, with no run."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

cli = Path(sys.argv[1]).resolve(strict=True)
here = Path(__file__).resolve().parent
fixture = here.parent / "hub-pack-review" / "inspection.pack.json"
lookup = here.parent / "pinned-map" / "lookup.pack.json"
mapper = lookup.with_name("mapper.pack.json")


def pin(p):
    return hashlib.sha256(p.read_bytes()).hexdigest()


def call(*args, code=None):
    result = subprocess.run([cli, *args], capture_output=True, timeout=15)
    assert not any(s in result.stdout + result.stderr for s in
                   (b"withheld-formula-literal", b"private-checker-path", b"other-private-value"))
    if code is None:
        assert result.returncode == 0 and not result.stderr, result.stderr
        return result.stdout
    assert result.returncode == 1 and not result.stdout, result
    assert json.loads(result.stderr)["code"] == code, result.stderr


def review(target, *deps):
    return call("hub-pack-review", "--profile", "v1", "--target", target, pin(target),
                *(item for dep in deps for item in ("--pack", dep, pin(dep))))


with TemporaryDirectory(prefix="atomloom-hub-compare-") as tmp:
    root = Path(tmp)
    before, after = (root / (s + ".review") for s in ("before", "after"))
    raw_before, raw_after = (root / (s + ".pack") for s in ("before", "after"))
    changed_csv, changed_text = "local.review.count_csv@1.0.0", "local.review.describe_amount@1.0.0"
    old_key, new_key = "local.review.limit@1.0.0", "local.review.limit@2.0.0"
    original = json.loads(fixture.read_bytes())
    original["operations"][old_key] = {
        "schema": 1, "name": "limit", "inputs": {}, "steps": [],
        "outputs": {"limit": {"value": 9223372036854775807}},
    }
    raw_before.write_text(json.dumps(original))
    before.write_bytes(review(raw_before, mapper, lookup))
    second = json.loads(raw_before.read_bytes())
    second["id"] = "local.review@2.0.0"
    csv = second["operations"][changed_csv]
    csv["inputs"]["enabled"] = "bool"
    csv["outputs"]["count"] = {"ref": "inputs.csv"}
    second["operations"][changed_text]["steps"][1]["with"]["value"]["value"] = "other-private-value"
    second["operations"][new_key] = second["operations"].pop(old_key)
    raw_after.write_text(json.dumps(second))
    fresh_lookup = root / "lookup-reformatted.pack"
    fresh_lookup.write_bytes(lookup.read_bytes() + b"\n")
    after.write_bytes(review(raw_after, fresh_lookup, mapper))

    def compare(l=before, r=after, code=None, rp=None):
        b = call("compare-hub-pack-reviews", "--profile", "v1", "--baseline", l, pin(l),
                 "--candidate", r, rp or pin(r), code=code)
        return None if b is None else json.loads(b)

    expected = {"schema": 1, "baseline_sha256": pin(before), "candidate_sha256": pin(after),
                "target_id_changed": True, "target_manifest_changed": True, "target_requires_changed": False,
                "operations": [
                    {"key": changed_csv, "reasons": ["inputs_changed", "outputs_changed", "plan_changed"]},
                    {"key": changed_text, "reasons": ["plan_changed"]},
                    {"key": old_key, "reasons": ["removed"]},
                    {"key": new_key, "reasons": ["added"]},
                ], "dependencies": [{"key": "local.lookup@1.0.0", "reasons": ["manifest_changed"]}]}
    assert compare() == expected
    rev = compare(after, before)
    assert rev == {**expected, "baseline_sha256":pin(after), "candidate_sha256":pin(before),
                   "operations": [*expected["operations"][:2], {"key": old_key, "reasons":["added"]},
                                  {"key": new_key, "reasons":["removed"]}]}
    assert compare(before, before) == {
        "schema":1, "baseline_sha256":pin(before), "candidate_sha256":pin(before),
        "target_id_changed":False, "target_manifest_changed":False,"target_requires_changed":False,
        "operations":[], "dependencies":[],
    }
    only_dep = root / "dependency-only.review"
    only_dep.write_bytes(review(raw_before, mapper, fresh_lookup))
    dep_only = compare(before, only_dep)
    assert not dep_only["target_manifest_changed"] and dep_only["operations"] == []
    assert dep_only["dependencies"] == expected["dependencies"]

    path = root / "private-checker-path"
    path.write_bytes(after.read_bytes() + b" ")
    compare(before, path, code="conflict", rp=pin(after))
    compare(before, path, code="invalid_input")
    path.write_bytes(review(lookup))
    compare(before, path, code="conflict")
    doc = json.loads(after.read_bytes())
    doc["operations"][0]["outputs"]["count"] = "float"
    path.write_text(json.dumps(doc, separators=(",", ":")) + "\n")
    compare(before, path, code="invalid_input")
    doc = json.loads(after.read_bytes())
    doc["target"]["requires"] = []
    path.write_text(json.dumps(doc, separators=(",", ":")) + "\n")
    compare(before, path, code="invalid_input")

    # Same output kind but different dependency relationship, verified against
    # real independent native-generated detached plans and no execution.
    mainless = json.loads(mapper.read_bytes())
    f = mainless["operations"]["local.mapper.item@1.0.0"]
    f["steps"] = [{"id":"amount","use":"object.get_int64@1.0.0",
                   "with":{"object":{"ref":"inputs.item"},"field":{"value":"amount"}}}]
    change = root / "mapper-direct.pack"
    change.write_text(json.dumps(mainless))
    path.write_bytes(review(raw_before, change))
    observed = compare(before, path)
    assert observed["dependencies"] == [
        {"key":"local.lookup@1.0.0","reasons":["removed"]},
        {"key":"local.mapper@1.0.0","reasons":["manifest_changed","requires_changed"]},
    ]
    assert observed["operations"] == [{"key":changed_text,"reasons":["plan_changed"]}]
print("Hub pack review comparison: native exact revisions, distinct type/plan/dependency drift and strict opaque receipt refusals.")
