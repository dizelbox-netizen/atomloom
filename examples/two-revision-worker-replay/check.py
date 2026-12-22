"""Synthetic offline two-revision Worker replay; no external source or effects."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli = Path(sys.argv[1]).resolve(strict=True)
here = Path(__file__).resolve().parent
sha = lambda b: hashlib.sha256(b).hexdigest()


def native(*argv, error=None):
    result = subprocess.run([cli, *argv], capture_output=True, timeout=15)
    assert b"private-fixture-note" not in result.stdout + result.stderr
    if error is not None:
        assert result.returncode == 1 and not result.stdout, result
        assert json.loads(result.stderr)["code"] == error, result.stderr
        return
    assert not result.returncode and not result.stderr, result.stderr
    return json.loads(result.stdout)


def encoded(value):
    return (json.dumps(value, sort_keys=True, separators=(",", ":")) + "\n").encode()


def inputs(updated):
    return {"decisions": [
        {"id":"before-cut","series":"m","at":19,"note":"private-fixture-note"},
        {"id":"at-cut","series":"m","at":20},
        {"id":"provenance","series":"p","at":25}],
        "releases":[
            {"series":"m","observed":10,"published":11,"value":7,"source":"first"},
            {"series":"p","observed":12,"published":13,"value":9,"source":"sensor-a"},
        ] + ([
            {"series":"m","observed":10,"published":20,"value":8,"source":"correction"},
            {"series":"p","observed":12,"published":20,"value":9,"source":"sensor-b"},
            {"series":"m","observed":11,"published":21,"value":100,"source":"future"},
        ] if updated else [])}


def exact(path, trusted):
    raw = path.read_bytes()
    if sha(raw) != trusted:
        raise ValueError("archive pin mismatch")
    return json.loads(raw)


ARCHIVE_PINS = {'before': 'd6fcb9625cf7d3fe1241f0c69f997b7ed84659986f77486eda1eb42461295d1c', 'after': '0ec596c444fa848d3d203f7c1590452d79d6d960bf24943f7635ee831ca8e3cc'}

PLAN_PIN = "582a21742c919307c9826ace0d41c4014ca6d8c26fbc539fd814f2080a5de9b2"
TASK_PINS = {
    "before": "a2486156d761c0b96d8068d6cd62f2bfb1bfaa4e9577a182da944404f8d96a3a",
    "after": "b0719d395450d115b192d6c969bf6ffbd54d112f4c9d4a71519eb596cb82d9c4",
}


def named_pair(before, after):
    projected = {}
    for revision, packet in (("before", before), ("after", after)):
        if (packet.get("job"), packet.get("status"), packet.get("attempt")) != (
                "archive-" + revision, "succeeded", 1):
            raise ValueError("wrong committed replay slot")
        projected[revision] = packet["result"]["evidence"]
    return projected


with tempfile.TemporaryDirectory(prefix="atomloom-historical-worker-") as tmp:
    root = Path(tmp)
    formula = native("compile-text", here / "flow.loom")
    plan = PLAN_PIN
    assert native("contract-text", here / "flow.loom")["plan_hash"] == plan
    expected = json.loads((here / "expected.json").read_bytes())
    slots = {}
    for revision in ("before", "after"):
        raw = encoded(inputs(revision == "after"))
        sample = root / (revision + ".json")
        sample.write_bytes(raw)
        pin = ARCHIVE_PINS[revision]
        sample.write_bytes(raw + b" ")
        try:
            exact(sample, pin)
        except ValueError:
            pass
        else:
            raise AssertionError("stale archive pin admitted")
        sample.write_bytes(raw)
        job = "archive-" + revision
        store = root / (revision + "-store")
        jobfile = root / (revision + "-job.json")
        jobfile.write_bytes(encoded({"schema":1,"id":job,"max_attempts":1,
                                     "formula":formula,"inputs":exact(sample,pin)}))
        bound = native("queue-check-job","--job",jobfile)
        assert bound == {"plan_sha256": plan, "task_sha256": TASK_PINS[revision]}
        native("queue-submit","--dir",store,"--job",jobfile)
        slots[revision] = (store, job, TASK_PINS[revision])
    assert slots["before"][2] != slots["after"][2]

    def result(slot, task=None, expected_plan=plan, error=None):
        store, job, task_pin = slots[slot]
        return native("queue-result-pinned","--dir",store,"--job",job,
                      "--expect-plan",expected_plan,"--expect-task",task or task_pin,error=error)

    for revision in slots:
        result(revision,error="temporary")
    canceled = root / "canceled-store"
    native("queue-submit","--dir",canceled,"--job",root / "before-job.json")
    receipt = native("queue-cancel","--dir",canceled,"--job","archive-before",
                     "--expect-plan",plan,"--expect-task",TASK_PINS["before"],"--attempt","0")
    assert receipt["status"] == "canceled"
    canceled_state = canceled / "state.json"
    snapshot = canceled_state.read_bytes(), canceled_state.stat().st_mtime_ns
    native("queue-result-pinned","--dir",canceled,"--job","archive-before","--expect-plan",plan,
           "--expect-task",TASK_PINS["before"],error="source_unavailable")
    assert snapshot == (canceled_state.read_bytes(), canceled_state.stat().st_mtime_ns)
    for revision in slots:
        store, _, _ = slots[revision]
        native("queue-run","--dir",store,"--node","local-a", "--limit","1")
    projected = {}
    for revision, other in (("before","after"),("after","before")):
        store, job, _ = slots[revision]
        state = store / "state.json"
        before = state.read_bytes(), state.stat().st_mtime_ns
        result(revision, task=slots[other][2], error="conflict")
        result(revision, expected_plan="0"*64, error="conflict")
        payload = result(revision)
        assert payload["job"] == job and payload["result"] == {"evidence":expected[revision]}
        assert result(revision) == payload
        assert before == (state.read_bytes(), state.stat().st_mtime_ns)
        projected[revision] = payload
    compare = root / "compare.json"
    try:
        named_pair(projected["after"], projected["before"])
    except ValueError:
        assert not compare.exists()
    else:
        raise AssertionError("reversed successful receipts admitted")
    compare.write_bytes(encoded(named_pair(projected["before"], projected["after"])))
    delta = native("run-text", here / "compare.loom", "--input", compare)["changed"]
    assert [row["id"] for row in delta] == ["at-cut","provenance"], delta
    assert [(row["before"], row["after"]) for row in delta] == list(zip(expected["before"][1:], expected["after"][1:]))
print("Two pinned Worker revisions: pre-cut unchanged; at-cut correction and provenance-only update; read-only exact slot matching.")
