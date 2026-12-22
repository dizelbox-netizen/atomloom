"""Recover explicit synthetic skipped WATCH slots without touching its store."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
import time

HERE = Path(__file__).resolve().parent
WATCH = "540ca6921f265bf0dba898a86e5ee76779237e7819e84ebf4728e8eec9ac9992"
REPLAY = "46368c83b3b5043216ebea3384dc9bc7b360feda071b5638491a28d20136fe99"
CAP = 16
LOW, HIGH = -(1 << 63), (1 << 63) - 1


def call(*args, payload=None, error=None, silent=False):
    run = subprocess.run([CLI, *args], input=payload, capture_output=True, timeout=15)
    if error is not None:
        assert run.returncode == 1 and not run.stdout
        assert json.loads(run.stderr)["code"] == error
        assert b"private-checker-payload" not in run.stderr
        return None
    assert run.returncode == 0 and not run.stderr, run.stderr
    if silent:
        assert not run.stdout
        return None
    return json.loads(run.stdout)


def snapshot(directory):
    # mtime is stable evidence of no rewrite; reads may legitimately change atime.
    return {p.name: (p.read_bytes(), p.stat().st_mtime_ns) for p in directory.iterdir()}


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def encoded(rows):
    return b"".join(json.dumps(row, separators=(",", ":")).encode("ascii") + b"\n" for row in rows)


def unique_pairs(pairs):
    result = dict(pairs)
    if len(result) != len(pairs):
        raise ValueError("duplicate archive field")
    return result


def replay_subset(raw, expect, source_slots, missed):
    """Strict fixture host admission; this is not a general archive reader."""
    if len(raw) > 4096 or sha(raw) != expect or not raw.endswith(b"\n"):
        raise ValueError("unreviewed archive bytes")
    rows = [json.loads(line.decode("ascii"), object_pairs_hook=unique_pairs) for line in raw.splitlines()]
    if not 1 <= len(rows) <= CAP:
        raise ValueError("archive row cap")
    if any(type(row) is not dict or row.keys() != {"slot", "reading", "offset"}
           or any(type(value) is not int or not LOW <= value <= HIGH for value in row.values()) for row in rows):
        raise ValueError("closed signed archive schema")
    if [row["slot"] for row in rows] != source_slots:
        raise ValueError("archive not the exact independently declared slot roster")
    wanted = set(missed)
    selected = [row for row in rows if row["slot"] in wanted]
    if [row["slot"] for row in selected] != missed:
        raise ValueError("missing replay slots")
    return encoded(selected)


def archive_rows(first):
    # Fixture input is written and pinned before the second clock observation.
    # Its samples do not depend on the later WATCH report or batch output.
    measurements = [(HIGH - 1, 1), (LOW + 1, -1), (11, 7), (123, 0)]
    return [dict(slot=first+i, reading=measurements[min(i, 3)][0],
                 offset=measurements[min(i, 3)][1]) for i in range(CAP)]


def expected_frames(slots):
    calibrated = (HIGH, LOW, 18)
    return [
        {"type": "record", "index": i, "outputs": {"slot": slot, "calibrated": calibrated[i] if i < 3 else 123}}
        for i, slot in enumerate(slots)
    ] + [{"type": "complete", "records": len(slots)}]


def check(root):
    state, out = root/"watch", root/"out"
    out.mkdir()
    config = root/"config.json"
    config.write_bytes(b'{"reading":31,"offset":11}')
    source = HERE/"watch.loom"
    replay = HERE/"replay.loom"
    assert call("contract-text", source)["plan_hash"] == WATCH
    assert call("contract-text", replay)["plan_hash"] == REPLAY
    watch = ("watch", source, "--state-dir", state, "--every", "1s", "--config", config,
             "--expect-plan", WATCH)
    first = call(*watch, "--once")
    assert first["ran"] and first["record"]["ticks"] == 1 and first["record"]["succeeded"] == 1
    first_slot = first["record"]["last_slot"]
    first_read = call(*watch, "--inspect-report", "--as-of", str(first_slot))
    due = first_read["next_due"]
    assert first_read["ticks"] == 1 and first_read["last_slot"] == first_slot and due == first_slot + 1
    archive = root/"archive.jsonl"
    original = archive_rows(due)
    declared_slots = list(range(due, due + CAP))
    archive.write_bytes(encoded(original))
    archive_pin = sha(archive.read_bytes())
    # Stock --as-of affects inspection only. The actual tick clock is read by
    # --once. This is one bounded 3.2s wait, never an ongoing timer or loop.
    time.sleep(3.2)
    latest = call(*watch, "--once")
    assert latest["ran"] and latest["record"]["ticks"] == 2 and latest["record"]["succeeded"] == 2
    current = latest["record"]["last_slot"]
    missed = list(range(due, current)) if due + 2 <= current < due + CAP else []
    assert 2 <= len(missed) < CAP, "fixture clock did not produce a bounded skip window"
    committed = snapshot(state)
    report_args = (*watch, "--inspect-report", "--as-of", str(current))
    report = call(*report_args)
    assert report["ticks"] == 2 and report["last_slot"] == current and report["last_outcome"] == "succeeded"
    assert report["coalesced"] == 0 and report["next_due"] == current + 1
    skip = call("inspect-interval", str(due), str(current), "1", "--policy", "skip", "--limit", str(CAP))
    backfill = call("inspect-interval", str(due), str(current - 1), "1", "--policy", "catch_up", "--limit", str(CAP))
    assert skip == {"due": [current], "skipped": len(missed), "next_due": current+1, "remaining": 0}
    assert backfill == {"due": missed, "skipped": 0, "next_due": current, "remaining": 0}
    read = (*watch, "--result", "--expect-slot", str(current), "--expect-tick", "2")
    receipt = {"slot": current, "tick": 2, "result": 42}
    assert call(*read) == receipt
    call(*watch, "--result", "--expect-slot", str(first_slot), "--expect-tick", "1", error="conflict")

    def publish(raw, expect, plan=REPLAY, error=None):
        inputs = replay_subset(raw, expect, declared_slots, backfill["due"])
        call("run-jsonl-file", replay, "--expect-plan", plan, "--max-records", str(CAP),
             "--directory", out, "--name", "recovered.jsonl", "--max-output-bytes", "4096",
             payload=inputs, error=error, silent=True)

    raw = archive.read_bytes()
    for changed, pin in (
        (raw + b"\n", archive_pin),
        (encoded(original[:-1]), sha(encoded(original[:-1]))),
        (encoded([original[0], *original[:-1]]), sha(encoded([original[0], *original[:-1]]))),
        (encoded([*original[:1], {**original[1], "offset": True}, *original[2:]]),
         sha(encoded([*original[:1], {**original[1], "offset": True}, *original[2:]]))),
    ):
        try:
            publish(changed, pin)
        except ValueError:
            assert not list(out.iterdir())
        else:
            raise AssertionError("invalid archive reached publication")
    publish(raw, archive_pin, plan="0"*64, error="conflict")
    overflow = encoded([{"slot": due, "reading": HIGH, "offset": 1}, *original[1:]])
    publish(overflow, sha(overflow), error="invalid_input")
    assert not list(out.iterdir())
    publish(raw, archive_pin)
    recovered = out/"recovered.jsonl"
    actual = recovered.read_bytes()
    assert actual.endswith(b"\n")
    assert [json.loads(line) for line in actual.splitlines()] == expected_frames(missed)
    published = snapshot(out)
    publish(raw, archive_pin, error="conflict")
    assert snapshot(out) == published
    assert call(*read) == receipt and call(*report_args) == report
    assert snapshot(state) == committed and sha(archive.read_bytes()) == archive_pin
    print(f"WATCH: recovered {len(missed)} skipped synthetic slots; exact signed values, no current replay or store change.")


if __name__ == "__main__":
    CLI = Path(sys.argv[1]).resolve(strict=True)
    if sys.platform not in ("darwin", "linux", "freebsd"):
        raise SystemExit("native durable WATCH example requires a supported Unix host")
    with TemporaryDirectory(prefix="atomloom-watch-backfill-") as scratch:
        check(Path(scratch))
