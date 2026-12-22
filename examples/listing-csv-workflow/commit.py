"""Import real authored pure formula across processes and retain its plan ID."""
from hashlib import sha256
import csv
import io
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli = Path(sys.argv[1]).resolve(strict=True)
fx = Path(__file__).resolve().parent


def call(*args, reject=None):
    p = subprocess.run([cli, *args], capture_output=True, timeout=20)
    if reject:
        assert p.returncode == 1 and not p.stdout, p
        assert json.loads(p.stderr)["code"] == reject, p.stderr
        return None
    assert p.returncode == 0 and not p.stderr, p.stderr
    return json.loads(p.stdout)


def sha(path):
    return sha256(path.read_bytes()).hexdigest()


def save(path, value):
    path.write_text(json.dumps(value, ensure_ascii=False), encoding="utf-8")


with tempfile.TemporaryDirectory(prefix="atomloom-authored-registry-") as t:
    temp = Path(t)
    formula, pack = fx / "flow.loom.json", temp / "workflow.pack.json"
    plan = call("validate", formula)["hash"]
    assert call("run-text", fx/"flow.loom", "--input", fx/"input.json") == call("run", formula, "--input", fx/"input.json")
    operation = "local.listing.csv@1.0.0"
    receipt = call("pack-wrap", formula, "--id", "local.listing@1.0.0", "--operation", operation,
                   "--expect-plan", plan, "--out", pack)
    pack_pin = sha(pack)
    store = temp / "registry"
    example = json.loads((fx / "input.json").read_bytes())
    original = example.pop("previous")
    expected = json.loads((fx / "expected.json").read_bytes())["report"]

    def entry(input_path, *, expected_plan=plan, expected_pack=pack_pin):
        return ("property-import", "--store", store, "--workflow", pack, expected_pack,
                "--operation", operation, "--expect-plan", expected_plan, "--input", input_path)

    earlier = temp / "original.csv.json"
    text = io.StringIO()
    columns = ["external_id","title","currency","price_minor","status","photo_ref","listing_ref"]
    writer = csv.DictWriter(text, fieldnames=columns)
    writer.writeheader()
    for row in original["listings"]:
        writer.writerow({key: row[key] for key in ("external_id","title","status")} |
                        {"currency":row["price"]["currency"],"price_minor":row["price"]["minor"]})
    save(earlier, {**example, "csv":text.getvalue(), "captured_at":100, "complete":True})
    later = temp / "patch.csv.json"
    save(later, example)

    call(*entry(earlier, expected_plan="0"*64), reject="conflict")
    assert not store.exists()
    call(*entry(earlier, expected_pack="0"*64), reject="conflict")
    assert not store.exists()

    first=call(*entry(earlier))
    assert first["state"] == original and first["imports"] == 1
    updated=call(*entry(later))
    assert updated["state"] == expected["state"] and updated["events"] == expected["events"]
    assert updated["imports"] == 2 and updated["run"]["run_sha256"] != first["run"]["run_sha256"]
    for row, source in ((first, earlier), (updated, later)):
        meta = row["run"]
        assert meta["operation"] == operation and meta["pack_sha256"] == pack_pin
        assert meta["plan_sha256"] == plan and meta["input_sha256"] == sha(source)
        assert len(meta["previous_state_sha256"]) == len(meta["run_sha256"]) == 64

    stored = (store / "state.json").read_bytes()
    status=call("property-status","--store",store)
    assert status["state"] == expected["state"] and status["history"][-1]["run"] == updated["run"]
    call(*entry(later), reject="conflict")
    hostile = temp / "no-caller-previous.json"
    save(hostile, {**example, "previous": original, "captured_at":300})
    call(*entry(hostile), reject="invalid_input")
    assert (store / "state.json").read_bytes() == stored

print("Authored listing formula: exact pinned pack/plan commits through host, run provenance survives restart, failures leave state unchanged.")
