"""Recheck the captured broker decision on the exact installed Sandbox release.

Never connects to the broker. Only read-only dashboard calls, a network-denied
historical test, and the offline research cache are used here.
"""
import argparse
import fcntl
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tarfile
from tempfile import TemporaryDirectory

from capture import capture
from compare import load_roster
from primary import versions
from search import ROOT, STATE, pack, pins, save, sha

ARCHIVES = ROOT / "data/sandbox-tests/SFB1/pilot-20261118/dashboard-release"
STUDY = ROOT / "docs/ui-audit/evidence/ozon-clock-2026-12-15"
RULES = "engine_lab_formulas.go"


def read(path):
    return json.loads(path.read_bytes())


def restore(directory, tag, expected, target):
    if not re.fullmatch(r"r[0-9]+", tag):
        raise ValueError("invalid release tag")
    listing = directory / f"dashboard-{tag}-source-files.json"
    archive = directory / f"dashboard-{tag}-source.tar.gz"
    if directory.is_symlink() or listing.is_symlink() or archive.is_symlink():
        raise ValueError("unexpected archive path")
    data = listing.read_bytes()
    if sha(data) != expected:
        raise ValueError("manifest does not match the captured release")
    pending = json.loads(data)
    if not isinstance(pending, dict) or RULES not in pending:
        raise ValueError("missing engine manifest")
    target.mkdir(mode=0o700)
    with tarfile.open(archive, "r:gz") as source:
        for entry in source:
            name = entry.name
            if (not entry.isfile() or name not in pending or Path(name).is_absolute()
                    or str(Path(name)) != name or any(x.startswith(".") for x in name.split("/"))
                    or entry.size > 64 << 20):
                raise ValueError("unexpected archive member")
            contents = source.extractfile(entry).read()
            if sha(contents) != pending.pop(name):
                raise ValueError("source hash mismatch")
            output = target / name
            output.parent.mkdir(parents=True, exist_ok=True)
            with output.open("xb") as stream:
                stream.write(contents)
    if pending:
        raise ValueError("incomplete source archive")


def entry_logic(source):
    # Include construction and sorting of the actual roster, not just the
    # ordered slice injected by the archived OZON replay.
    text = (source / RULES).read_bytes()
    parts = []
    for method in (b"readLabFormulaCycle", b"applyLabFormulaQuotes"):
        key = b"func (e *Engine) " + method + b"("
        if text.count(key) != 1:
            raise ValueError("unknown order implementation")
        start = text.index(key)
        parts.append(text[start:text.index(b"\n}",start)+2])
    return sha(b"\n".join(parts))


def prove(home, tag, snapshot, work):
    ref = read(home/"engine-order/calibration.json")
    if (ref != read(STUDY/"calibration.json") or ref["inputs"] != pins()
            or ref["engines"] != versions(home/"engine-order/bin")
            or ref["exactControls"] != 20 or ref["matchedDecision"] is not True
            or ref["executionAuthorized"] is not False or ref["validatedOOS"] is not False):
        raise ValueError("reference study or replay binaries changed")
    original, current = work/"reference", work/"current"
    restore(ARCHIVES, "r763", ref["release"], original)
    restore(ARCHIVES, tag, snapshot["release"], current)
    source = entry_logic(current)
    if source != entry_logic(original):
        raise ValueError("ranking code changed, repeat the simulator calibration")
    # The verifier recomputes the 20 historical controls and checks the
    # filled order, its clock and the alternative numeric winner.
    subprocess.run([sys.executable, "-B", str(STUDY/"verify.py")], cwd=ROOT, check=True)
    subprocess.run(["/bin/bash", str(STUDY/"receipt.sh"), str(current), str(work)],
                   cwd=ROOT, check=True)
    decision = read(work/"receipt.json")
    if (sha(pack(decision)) != ref["receipt"] or decision["environment"] != "SANDBOX"
            or decision["rankings"]["engine"]["winner"] != 166
            or decision["rankings"]["numeric"]["winner"] != 68):
        raise ValueError("new build did not reproduce the historical decision")
    return dict(release=snapshot["release"], reference=sha(pack(ref)), decision=ref["receipt"],
                controls=ref["experiment"], orderSource=source, exactControls=ref["exactControls"],
                executionAuthorized=False, validatedOOS=False, matchedDecision=True)


def archive(path, value):
    if path.parent.is_symlink() or path.is_symlink():
        raise ValueError("unexpected archive location")
    if path.exists():
        if read(path) != value:
            raise ValueError("conflicting archived evidence")
    else:
        save(path, value)


def install(home, snapshot, confirmation, work):
    from engine_order import calibration_for
    from worker import refresh_comparison
    root = home/"engine-order"
    with (home.parent/"worker.lock").open("a") as worker_lock:
        fcntl.flock(worker_lock, fcntl.LOCK_EX)
        with (home/"comparison.lock").open("a") as guard:
            fcntl.flock(guard, fcntl.LOCK_EX)
            capture(work/"after.json")
            after = load_roster(work/"after.json")
            if (after["release"] != snapshot["release"] or after["selection"] != snapshot["selection"]
                    or confirmation["release"] != after["release"]):
                raise ValueError("live release, sizing or assignments changed")
            old = load_roster(home/"roster.json")
            archive(root/"snapshots"/(sha(pack(old))+".json"), old)
            archive(root/"confirmations"/(after["release"]+".json"), confirmation)
            proof = calibration_for(root, after["release"])
            if proof["inputs"] != pins() or proof["engines"] != versions(root/"bin"):
                raise ValueError("calibration changed before publication")
            save(home/"roster.json", after)
        # refresh_comparison takes its own comparison.lock.
        if not refresh_comparison(home):
            raise RuntimeError("comparison not published, check the research service")
        from service import review_status
        state = review_status(home)
        if (not state["currentSnapshotMatches"] or state["engineOrder"]["state"] != "verified"
                or state["captured"] != after["asOf"]):
            raise RuntimeError("release comparison is unverified")
        print(json.dumps(state["engineOrder"],ensure_ascii=False))


def main():
    cli = argparse.ArgumentParser()
    cli.add_argument("release", help="installed tag, e.g. r779")
    cli.add_argument("--publish",action="store_true",help="refresh the offline comparison")
    args = cli.parse_args()
    if not __debug__:
        raise RuntimeError("verification requires assertions")
    os.umask(0o077)
    os.nice(12)
    home=STATE/"comparison"
    with TemporaryDirectory(prefix="tt-check-order-") as tmp:
        work=Path(tmp).resolve()
        capture(work/"before.json")
        snapshot=load_roster(work/"before.json")
        confirmation=prove(home,args.release,snapshot,work)
        print(json.dumps(confirmation),flush=True)
        if args.publish:
            install(home,snapshot,confirmation,work)


if __name__ == "__main__":
    main()
