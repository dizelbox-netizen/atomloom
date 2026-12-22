"""Run two distinct stock, offline checks against reviewed synthetic revisions."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile


HERE = Path(__file__).resolve().parent
ROOT = HERE.parent
SUITE = ROOT / "paired-app-replay" / "suite.json"
SUITE_PIN = "2b2aa2db46daefc389b8ca1971a4450d54e8d839b6fedb42313c91abf3ad0f4f"
BASE_PIN = "061484691a0ad345c6c0b51e77667be6a96c005c25a94f80890238021ca9d941"
CANDIDATE_PIN = "8531c2b74a23920251fed6005e786e066fd2e680b34c550cab1385fb5e17dacf"
BASE_PACKS = (
    "63bb081c796227b39fcda254a9918b53a86e1eeb3866224970a30c5eb817af7e",
    "9d88e9c3162549f85ecc313186bf43fb470e5d6ab8f1a621bb44defd232f77fd",
)
CANDIDATE_PACKS = (
    "439826ca563a751ac4099e71513988b5f5b476d9df6922a6152abe462dea7a3d",
    "fa10e1ba432697b74b65440b9637a07db71ee41a49675dd0be71b0d119d5ffb9",
)


def require(condition, message):
    if not condition:
        raise SystemExit(message)


def pin(raw):
    return hashlib.sha256(raw).hexdigest()


def packs(flag, directory, hashes):
    return [
        value
        for name, digest in zip(("lookup.pack.json", "mapper.pack.json"), hashes)
        for value in (flag, directory / name, digest)
    ]


def review(cli, scratch):
    def call(*args, conflict=False):
        result = subprocess.run([cli, *args], cwd=scratch, stdin=subprocess.DEVNULL,
                                capture_output=True, timeout=25, check=False)
        if conflict:
            require(result.returncode == 1 and not result.stdout
                    and json.loads(result.stderr).get("code") == "conflict",
                    "Stale lock pin did not fail closed")
            return None
        require(result.returncode == 0 and not result.stderr,
                f"Stock command failed: {args[0]}")
        return result.stdout

    def lock(manifest, directory, hashes, expected, name):
        raw = call("app-lock", manifest, *packs("--pinned-pack", directory, hashes))
        require(pin(raw) == expected, "Rebuilt lock differs from the reviewed pin")
        path = scratch / name
        path.write_bytes(raw)
        return manifest, path, expected, directory, hashes

    def sides(left, right):
        lm, ll, lp, ld, lh = left
        rm, rl, rp, rd, rh = right
        return ("--baseline", lm, ll, lp, "--candidate", rm, rl, rp,
                *packs("--baseline-pack", ld, lh),
                *packs("--candidate-pack", rd, rh))

    baseline = lock(ROOT / "pinned-workbench" / "app.json", ROOT / "pinned-map",
                    BASE_PACKS, BASE_PIN, "baseline.lock.json")
    candidate = lock(HERE / "candidate.json", ROOT / "paired-app-replay",
                     CANDIDATE_PACKS, CANDIDATE_PIN, "candidate.lock.json")
    pair = sides(baseline, candidate)
    locks = {"schema": 1, "baseline_lock_sha256": BASE_PIN,
             "candidate_lock_sha256": CANDIDATE_PIN}
    structural = json.loads(call("compare-app-contracts", *pair))
    require(structural == {
        **locks, "status": "changed", "structural_changed": True,
        "shared_route_plan_changed": True, "routes": [
            {"method": "POST", "path": "/api/check", "reasons": ["plan_changed"]},
            {"method": "POST", "path": "/api/preview", "reasons": ["added"]},
        ],
    }, "Unexpected contract comparison")

    # Check the independent oracle bytes before giving the suite to native replay.
    require(pin(SUITE.read_bytes()) == SUITE_PIN, "Reviewed suite bytes changed")
    replay = json.loads(call("compare-app-replay", SUITE, *pair))
    require(replay == {
        **locks, "status": "compared", "suite_sha256": SUITE_PIN, "cases": 6,
        "baseline_matches": 4, "candidate_matches": 4, "both_match": 3,
        "both_miss": 1, "regressions": 1, "improvements": 1,
        "status_disagreements": 0, "format_disagreements": 0, "body_disagreements": 3,
    }, "Unexpected behavior comparison")

    identical = sides(baseline, baseline)
    same_locks = {**locks, "candidate_lock_sha256": BASE_PIN}
    require(json.loads(call("compare-app-contracts", *identical)) == {
        **same_locks, "status": "unchanged", "structural_changed": False,
        "shared_route_plan_changed": False, "routes": [],
    }, "Identical revisions reported structural change")
    require(json.loads(call("compare-app-replay", SUITE, *identical)) == {
        **replay, **same_locks, "both_match": 4, "both_miss": 2,
        "regressions": 0, "improvements": 0, "body_disagreements": 0,
    }, "Identical revisions reported behavioral disagreements")

    stale = list(candidate)
    stale[2] = "0" * 64
    for command in (("compare-app-contracts",), ("compare-app-replay", SUITE)):
        call(*command, *sides(baseline, stale), conflict=True)
    require(pin(baseline[1].read_bytes()) == BASE_PIN
            and pin(candidate[1].read_bytes()) == CANDIDATE_PIN, "Reviewed locks changed")

    print(json.dumps({"contract": structural, "replay": replay}, indent=2))


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: check.py /absolute/path/to/trusted/atomloom")
    binary = Path(sys.argv[1]).resolve(strict=True)
    with tempfile.TemporaryDirectory(prefix="atomloom-revision-review-") as tmp:
        review(binary, Path(tmp))
