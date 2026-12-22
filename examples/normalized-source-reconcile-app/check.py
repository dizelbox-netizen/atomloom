"""Actual native packaging, locked invocation, and optional loopback acceptance."""
import hashlib
import html
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

ROOT = Path(__file__).resolve().parent
ORIGINAL = ROOT.parent / "normalized-source-reconcile"
SOURCE_PLAN = "f1902219b6b3536765a720b1af9a595ea843b1cf97841b4683ea3149fb6413d1"
BIN = Path(sys.argv[1]).resolve(strict=True)


def digest(raw):
    return hashlib.sha256(raw).hexdigest()


def native(*args, payload=None, reject=None):
    run = subprocess.run([BIN, *args], input=payload, capture_output=True, timeout=20)
    if reject:
        assert run.returncode and not run.stdout and json.loads(run.stderr)["code"] == reject
        return None
    if run.returncode or run.stderr:
        raise ValueError("unexpected CLI diagnostic")
    return run.stdout


fixture = (ORIGINAL / "input.json").read_bytes()
expected = json.loads((ORIGINAL / "expected.json").read_bytes())
manifest, lock = ROOT / "app.json", ROOT / "app.lock.json"
lock_data = json.loads(lock.read_bytes())
with TemporaryDirectory(prefix="atomloom-source-app-") as tmp:
    d = Path(tmp)
    pack = d / "pack.json"
    flow = ORIGINAL / "flow.loom.json"
    wrapped = json.loads(native("pack-wrap", flow, "--id", "normalize@1.0.0", "--operation",
                                "normalize.compare@1.0.0", "--expect-plan", SOURCE_PLAN, "--out", pack))
    assert wrapped["plan_sha256"] == SOURCE_PLAN
    pack_pin = digest(pack.read_bytes())
    assert [pack_pin] == lock_data["pack_sha256"] == [wrapped["sha256"]]
    packages = ["--pinned-pack", pack, pack_pin]
    assert native("app-lock", manifest, *packages) == lock.read_bytes()
    assert json.loads(native("run", flow, "--input", ORIGINAL / "input.json")) == expected
    flags = ["--lock", lock, "--lock-sha256", digest(lock.read_bytes()),
             "--expect-plan", lock_data["routes"][0]["plan_sha256"], *packages]
    route = ["app-invoke", manifest, "POST", "/compare"]
    assert json.loads(native(*route, *flags, payload=fixture)) == {"result": expected}
    unknown = json.loads(fixture)
    unknown["unexpected"] = []
    native(*route, *flags, payload=json.dumps(unknown).encode(), reject="invalid_input")
    native(*route, *flags, payload=b'{"before":[],"before":[]}', reject="invalid_input")
    stale = d / "changed.json"
    stale.write_bytes(manifest.read_bytes() + b"\n")
    native("app-invoke", stale, "POST", "/compare", *flags, payload=b"invalid", reject="conflict")
    marked = json.loads(fixture)
    marker = "<b>label</b>"
    marked["before"][0][marker] = marked["before"][0].pop("state_code")
    marked["before_priority"].insert(0, marker)

    def table(caption, headings, rows):
        head = "".join(f'<th scope="col">{label}</th>' for label in headings)
        body = "".join("<tr>" + "".join(f"<td>{html.escape(str(v))}</td>" for v in row) + "</tr>"
                       for row in rows)
        return f"<table><caption>{caption}</caption><thead><tr>{head}</tr></thead><tbody>{body}</tbody></table>"

    headings = ("Record ID", "Status", "Source field")
    before = [(r["id"], r["status"], marker if i == 0 else r["status_from"])
              for i, r in enumerate(expected["before_provenance"])]
    after = [(r["id"], r["status"], r["status_from"]) for r in expected["after_provenance"]]
    html_golden = (table("Observed change IDs", ("Record ID",), [(r["id"],) for r in expected["observed_diff"]])
                   + table("Before: status provenance", headings, before)
                   + table("After: status provenance", headings, after))
    replay = d / "report-replay.json"
    replay.write_text(json.dumps({"schema": 1, "cases": [
        {"method":"POST","target":"/report","format":"html","status":200,"input":marked,"expected":html_golden}
    ]}))
    replay_report = json.loads(native("replay-app", manifest, replay, "--lock", lock, *packages))
    assert replay_report == {"passed": True, "cases": 1, "mismatches": []}
    if len(sys.argv) == 3:
        subprocess.run([Path(sys.argv[2]).resolve(strict=True), ROOT, ORIGINAL, pack, pack_pin],
                       check=True, timeout=20)
print("Locked source app: exact changes/provenance, unknown/duplicate/stale rejection verified.")
