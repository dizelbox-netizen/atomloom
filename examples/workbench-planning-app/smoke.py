"""Run synthetic planning review on the real local CLI with no listener."""
from copy import deepcopy
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory


def require(condition, message):
    if not condition:
        raise SystemExit(message)


def main():
    if len(sys.argv) != 2:
        raise SystemExit("usage: smoke.py BUILT_ATOMLOOM")
    binary = Path(sys.argv[1]).resolve(strict=True)
    here = Path(__file__).resolve().parent
    companion = here.parent / "imported-workbench-plan"
    flow = companion / "flow.loom.json"
    input_file = companion / "input.json"
    manifest = here / "app.json"
    source = flow.read_bytes()
    values = json.loads(input_file.read_bytes())
    expected = json.loads((companion / "expected.json").read_bytes())

    with TemporaryDirectory(prefix="atomloom-workbench-app-") as directory:
        scratch = Path(directory)

        def cli(*args):
            call = subprocess.run(
                [binary, *args], cwd=scratch, stdin=subprocess.DEVNULL,
                capture_output=True, timeout=20,
            )
            require(call.returncode == 0 and not call.stderr,
                    f"{args[0]} failed: {call.stderr.decode('utf-8', 'replace')}")
            return json.loads(call.stdout)

        # Embed the already checked-in operation's exact bytes; do not keep
        # a second independently maintained copy of its formula.
        pack = scratch / "workbench.pack.json"
        pack_bytes = (
            b'{"schema":1,"id":"demo.workbench@1.0.0","operations":'
            b'{"demo.workbench.inspect@1.0.0":' + source + b'}}\n'
        )
        pack.write_bytes(pack_bytes)
        pin = sha256(pack_bytes).hexdigest()
        pack_flags = ["--pinned-pack", pack, pin]

        require(cli("run", flow, "--input", input_file) == expected,
                "standalone imported planning formula differs from its golden")
        direct = cli("validate", flow, "--input", input_file)
        report = cli("check-app", manifest, *pack_flags)
        routes = {row["path"]: row for row in report["routes"]}
        outputs = {"/critical-path": "critical", "/schema-drift": "drift"}
        require(set(routes) == set(outputs), "unexpected reviewer routes")
        require(direct["inputs_checked"] and all(
            row["plan"] == direct["hash"]
            and row["method"] == "POST"
            and row["output"] == outputs[path]
            for path, row in routes.items()
        ), "an app route no longer uses the exact standalone imported plan")

        lock = cli("app-lock", manifest, *pack_flags)
        require(lock["manifest_sha256"] == sha256(manifest.read_bytes()).hexdigest()
                and lock["pack_sha256"] == [pin], "app lock does not bind the staged inputs")
        lock_file = scratch / "review.lock.json"
        lock_file.write_text(json.dumps(lock), encoding="utf-8")
        require(cli("verify-app-lock", manifest, "--lock", lock_file, *pack_flags) ==
                {"status": "unchanged", "changed": []}, "workbench reviewer lock failed verification")

        suite = {"schema": 1, "cases": [
            {"method": "POST", "target": route, "input": values, "status": 200,
             "format": "json", "expected": expected[output]}
            for route, output in outputs.items()
        ]}
        suite_path = scratch / "replay.json"
        suite_path.write_text(json.dumps(suite), encoding="utf-8")
        require(cli("replay-app", manifest, suite_path, "--lock", lock_file, *pack_flags) ==
                {"passed": True, "cases": 2, "mismatches": []},
                "reviewer did not reproduce critical path and schema drift")

        wrong = deepcopy(suite)
        wrong["cases"][0]["expected"]["duration"] += 1
        wrong_path = scratch / "mismatch.json"
        wrong_path.write_text(json.dumps(wrong), encoding="utf-8")
        require(cli("replay-app", manifest, wrong_path, "--lock", lock_file, *pack_flags) ==
                {"passed": False, "cases": 2, "mismatches": [1]},
                "a changed critical-path expectation was not isolated")

    print("Workbench planning app: identical source plan, pinned lock, 2/2 socket-free handler cases.")


if __name__ == "__main__":
    main()
