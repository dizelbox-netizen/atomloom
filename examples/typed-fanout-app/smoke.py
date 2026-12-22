"""Build a review-only typed fanout route from the already verified plan."""
from copy import deepcopy
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory


def require(condition, explanation):
    if not condition:
        raise SystemExit(explanation)


def main():
    if len(sys.argv) != 2:
        raise SystemExit("usage: smoke.py BUILT_ATOMLOOM")
    binary = Path(sys.argv[1]).resolve(strict=True)
    here = Path(__file__).resolve().parent
    fixture = here.parent / "typed-fanout-synthesis"
    goal, train, validation, holdout = (
        fixture / f"{name}.json" for name in ("goal", "train", "validation", "holdout")
    )
    manifest = here / "app.json"
    packaged_operation = "demo.fanout.review@1.0.0"
    with TemporaryDirectory(prefix="atomloom-fanout-app-") as directory:
        work = Path(directory)

        def cli(*args, reject=None):
            call = subprocess.run(
                [binary, *args], cwd=work, stdin=subprocess.DEVNULL,
                capture_output=True, timeout=22,
            )
            if reject:
                require(call.returncode == 1 and not call.stdout,
                        f"{args[0]} unexpectedly succeeded or published a report")
                require(json.loads(call.stderr)["code"] == reject,
                        f"{args[0]} returned unexpected refusal: {call.stderr!r}")
                return None
            require(call.returncode == 0 and not call.stderr,
                    f"{args[0]} failed: {call.stderr!r}")
            return json.loads(call.stdout)

        def json_file(name, value):
            path = work / name
            path.write_text(json.dumps(value, ensure_ascii=True), encoding="ascii")
            return path

        freeze = work / "fanout-frozen.json"
        made = cli("synthesize-fanout", goal, train, validation, "--out", freeze)
        frozen_bytes = freeze.read_bytes()
        pin = sha256(frozen_bytes).hexdigest()
        require(pin == made["sha256"], "freeze receipt differs from exact artifact")
        wrong_pin = ("1" if pin[0] == "0" else "0") + pin[1:]
        cli("verify-fanout", freeze, wrong_pin, holdout, reject="conflict")
        verified = cli("verify-fanout", freeze, pin, holdout)
        reviewed_plan = verified["plan_sha256"]
        require(verified["sha256"] == pin and reviewed_plan == made["plan_sha256"]
                and verified["passed"] is True
                and verified["metrics"]["Cases"] == verified["metrics"]["Correct"] == 4,
                "independent held-out verifier did not approve this synthetic fixture")
        require(freeze.read_bytes() == frozen_bytes, "verification edited the freeze")

        # The fixture operator explicitly selects this verified artifact and no
        # other candidate. Re-parse only the exact verified bytes after success.
        formula = json_file("selected.loom.json", json.loads(frozen_bytes)["document"])
        require(cli("validate", formula)["hash"] == reviewed_plan,
                "selected source does not rebuild the independently verified plan")
        pack = work / "fanout.pack.json"
        receipt = cli("pack-wrap", formula, "--id", "demo.fanout@1.0.0",
                      "--operation", packaged_operation,
                      "--expect-plan", reviewed_plan, "--out", pack)
        pack_bytes = pack.read_bytes()
        pack_pin = sha256(pack_bytes).hexdigest()
        require(receipt == {"id": "demo.fanout@1.0.0", "operation": packaged_operation,
                            "plan_sha256": reviewed_plan, "sha256": pack_pin},
                "pack receipt no longer binds the verified plan and exact bytes")
        pack_args = ("--pinned-pack", pack, pack_pin)
        wrong_pack = ("1" if pack_pin[0] == "0" else "0") + pack_pin[1:]
        cli("app-lock", manifest, "--pinned-pack", pack, wrong_pack, reject="conflict")
        lock = cli("app-lock", manifest, *pack_args)
        require(lock["manifest_sha256"] == sha256(manifest.read_bytes()).hexdigest()
                and lock["pack_sha256"] == [pack_pin], "app lock lost exact source pins")
        lock_file = json_file("app.lock.json", lock)
        require(cli("verify-app-lock", manifest, "--lock", lock_file, *pack_args)
                == {"status": "unchanged", "changed": []}, "locked app failed verification")

        cases = json.loads(holdout.read_bytes())
        near_max = next(case["expected"] for case in cases if case["case_id"] == "holdout-max")
        require(type(near_max["count"]) is int and near_max["count"] == 1
                and near_max["lines"] == '{"end":9223372036854775807,"start":9223372036854775802}\n',
                "fixture has lost its fixed near-MaxInt64 oracle")
        suite = {"schema": 1, "cases": [
            {"method": "POST", "target": "/overlap-summary", "input": case["input"],
             "status": 200, "format": "json", "expected": case["expected"]}
            for case in cases
        ]}
        suite_path = json_file("replay.json", suite)
        require(cli("replay-app", manifest, suite_path, "--lock", lock_file, *pack_args)
                == {"passed": True, "cases": 4, "mismatches": []},
                "socket-free handler changed a held-out result")

        wrong = deepcopy(suite)
        i = next(i for i, case in enumerate(cases) if case["case_id"] == "holdout-max")
        wrong["cases"][i]["expected"]["lines"] = near_max["lines"].replace(
            "9223372036854775807", "9223372036854775806"
        )
        require(cli("replay-app", manifest, json_file("changed-oracle.json", wrong),
                    "--lock", lock_file, *pack_args)
                == {"passed": False, "cases": 4, "mismatches": [i + 1]},
                "one-tick near-MaxInt64 drift did not fail its isolated route case")
        altered_manifest = work / "altered-app.json"
        altered_manifest.write_bytes(manifest.read_bytes() + b"\n")
        cli("replay-app", altered_manifest, suite_path, "--lock", lock_file,
            *pack_args, reject="conflict")
        require(freeze.read_bytes() == frozen_bytes and pack.read_bytes() == pack_bytes,
                "verification or replay rewrote selected artifacts")

    print("Typed fanout app: independently verified and explicitly selected plan; "
          "exact pack and app lock; 4/4 socket-free cases; pin and drift checks passed.")


if __name__ == "__main__":
    main()
