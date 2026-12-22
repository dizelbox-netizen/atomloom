"""Compile-only independent review of two synthetic named operations."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

cli = Path(sys.argv[1]).resolve(strict=True)
here = Path(__file__).resolve().parent
target = here / "inspection.pack.json"
lookup = here.parent / "pinned-map" / "lookup.pack.json"
mapper = lookup.with_name("mapper.pack.json")


def pin(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def spec(path):
    return ("--pack", path, pin(path))


def run(*args, error=None):
    result = subprocess.run([cli, *args], capture_output=True, timeout=15)
    assert b"withheld-formula-literal" not in result.stdout + result.stderr
    assert b"withheld-file-path" not in result.stdout + result.stderr
    if error is not None:
        assert result.returncode == 1 and not result.stdout, result
        assert json.loads(result.stderr)["code"] == error, result.stderr
    else:
        assert not result.returncode and not result.stderr, result.stderr
        return result.stdout


def review(pack=target, dependencies=(mapper, lookup), error=None, checksum=None):
    return run("hub-pack-review", "--profile", "v1", "--target", pack, checksum or pin(pack),
               *(part for dep in dependencies for part in spec(dep)), error=error)


raw = review()
assert review(dependencies=(lookup, mapper)) == raw
got = json.loads(raw)
assert list(got) == ["schema", "target", "dependencies", "operations"]
assert got["schema"] == 1
assert got["target"] == {"id": "local.review@1.0.0", "sha256": pin(target), "requires": ["local.mapper@1.0.0"]}
assert got["dependencies"] == [
    {"pack": "local.lookup@1.0.0", "manifest_sha256": pin(lookup), "requires": []},
    {"pack": "local.mapper@1.0.0", "manifest_sha256": pin(mapper), "requires": ["local.lookup@1.0.0"]},
]
expected = [("local.review.count_csv@1.0.0", {"csv": "string"}, {"count": "int64"}),
            ("local.review.describe_amount@1.0.0", {"item": "object"}, {"record": "object"})]
assert [(x["key"], x["inputs"], x["outputs"]) for x in got["operations"]] == expected
ordered = (*spec(lookup), *spec(mapper), *spec(target))
typed = json.loads(run("hub-search-typed", *ordered, "--id", got["target"]["id"]))
assert typed["total"] == 2 and "next" not in typed
for op, independent in zip(got["operations"], typed["operations"], strict=True):
    lock = json.loads(run("hub-lock", op["key"], *ordered))
    assert op == {"key": independent["key"], "plan_sha256": independent["hash"],
                  "inputs": independent["inputs"], "outputs": independent["outputs"]}
    assert op["plan_sha256"] == lock["plan_sha256"]
review(dependencies=(mapper,), error="invalid_version")
with TemporaryDirectory(prefix="atomloom-hub-review-") as tmp:
    ro = Path(tmp)
    changed = ro / "withheld-file-path-changed"
    changed.write_bytes(target.read_bytes() + b"\n")
    review(changed, checksum=pin(target), error="conflict")
    fmt = json.loads(review(changed))
    assert fmt == {**got, "target": {**got["target"], "sha256": pin(changed)}}
    changed.write_bytes(target.read_bytes().replace(b"withheld-formula-literal", b"other-source-literal"))
    drift = json.loads(review(changed))["operations"]
    assert drift[0] == got["operations"][0]
    assert drift[1]["plan_sha256"] != got["operations"][1]["plan_sha256"]
    extra = ro / "withheld-file-path-extra"
    extra.write_text(json.dumps({"schema": 1, "id": "local.extra@1.0.0", "operations": {
        "local.extra.noop@1.0.0": {"schema": 1, "name": "extra", "inputs": {}, "steps": [],
                                  "outputs": {"unit": {"value": 0}}}}}))
    for deps in ((extra, mapper, lookup), (mapper, lookup, extra)):
        review(dependencies=deps, error="conflict")
    missing = ro / "withheld-file-path-missing"
    run("hub-pack-review", "--profile", "v2", "--target", missing, pin(target), error="invalid_input")
    run("hub-pack-review", "--target", missing, pin(target), error="invalid_input")
    run("hub-pack-review", "--profile", "v1", "--target", missing, pin(target),
        "--pack", missing, pin(lookup), error="invalid_input")
print("Hub pack review: two exact target-only contracts, closed dependency order, no source or dispatch.")
