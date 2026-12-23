"""Run a bounded offline acceptance check through a pinned native AtomLoom CLI."""
import argparse
import copy
import hashlib
import json
from pathlib import Path
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent


def load(name):
    return json.loads((HERE / name).read_text())


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("cli", type=Path)
    parser.add_argument("--expected-cli-sha256", required=True)
    args = parser.parse_args()
    cli = args.cli.resolve(strict=True)
    digest = hashlib.sha256(cli.read_bytes()).hexdigest()
    assert digest == args.expected_cli_sha256, "CLI digest mismatch"

    def command(*argv):
        return subprocess.run([str(cli), *map(str, argv)], capture_output=True,
                              timeout=10, check=False)

    compile_result = command("compile-text", HERE / "flow.loom")
    assert compile_result.returncode == 0, compile_result.stderr
    assert json.loads(compile_result.stdout) == load("flow.loom.json")

    def both(path, require_error=False):
        a = command("run-text", HERE / "flow.loom", "--input", path)
        b = command("run", HERE / "flow.loom.json", "--input", path)
        if require_error:
            assert a.returncode != 0 and b.returncode != 0, (a, b)
            assert not a.stdout.strip() and not b.stdout.strip(), (a.stdout, b.stdout)
            return
        assert a.returncode == b.returncode == 0, (a.stderr, b.stderr)
        assert a.stdout == b.stdout, "text and JSON output bytes differ"
        return json.loads(a.stdout)

    for prefix in ("", "clean-", "reversed-"):
        r = both(HERE / (prefix + "input.json"))
        assert r == load(prefix + "expected.json"), (prefix, r)
        print(prefix + "fixture: exact expected output; text and JSON identical")

    clean = load("clean-input.json")
    with tempfile.TemporaryDirectory(prefix="atomloom-temporal-audit-") as tmp:
        path = Path(tmp) / "case.json"

        def run_case(name, change, reject=False, check=None):
            case = copy.deepcopy(clean)
            change(case)
            path.write_text(json.dumps(case))
            report = both(path, reject)
            if not reject:
                assert report["eligible_for_review"] is False, (name, report)
                check(report)
            print(name + (": rejected without output" if reject else ": ineligible, expected isolated reason"))

        def duplicate(x):
            x["rows"][2]["id"] = x["rows"][1]["id"]

        def check_duplicate(r):
            assert r["train_calibration_duplicate_ids"] == [{"id": "t"}]
            assert not r["train_calibration_overlaps"]
            assert r["train_before_calibration"] and r["calibration_before_holdout"]
            assert r["as_of"]["failed_checks"] == 0

        run_case("duplicate_id_without_overlap", duplicate, check=check_duplicate)

        def future(x):
            x["rows"][0]["available"] = 16
            x["witness_limit"] = 0

        def check_future(r):
            assert r["as_of"]["failed_checks"] == 1 and r["as_of"]["truncated"]
            assert r["as_of"]["issues"] == []
            assert r["train_before_calibration"] and r["calibration_before_holdout"]
            assert not any(r[k] for k in r if k.endswith("_overlaps") or k.endswith("_duplicate_ids"))

        run_case("future_availability_with_zero_witness_limit", future, check=check_future)
        run_case("unrecognized_partition",
                 lambda x: x["rows"].append(dict(x["rows"][0], partition="unknown")), reject=True)
        run_case("empty_partition", lambda x: x["rows"].pop(0), reject=True)
        run_case("duplicate_id_within_partition",
                 lambda x: x["rows"].append(dict(x["rows"][1])), reject=True)
        run_case("reversed_window", lambda x: x["rows"][0].update(start=16), reject=True)
        run_case("missing_partition", lambda x: x["rows"][0].pop("partition"), reject=True)
        run_case("missing_decision", lambda x: x["rows"][1].pop("decision"), reject=True)

        def missing_availability(x):
            x["rows"][0].pop("available")

        def check_missing(r):
            assert r["as_of"]["failed_checks"] == 2
            assert [issue["status"] for issue in r["as_of"]["issues"]] == ["missing_operand"] * 2

        run_case("missing_availability_is_not_clean", missing_availability, check=check_missing)
    print("PASS: 3 exact fixtures and 9 adversarial cases, both formula forms")


if __name__ == "__main__":
    main()
