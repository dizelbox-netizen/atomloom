"""Independent CLI witness for a user-selected, non-winning grid tuple."""
import hashlib
import json
import subprocess
import sys
from pathlib import Path
from tempfile import TemporaryDirectory


REQUEST = "e0ad61e28bf4ac5530baed68eb1b04b18c94d7e05376e2feedad312c7d720b30"
FORMULA = "32dcb092f147f4aac2abde78c08308fdf25d1d84a95c92cecb454728f4fb46be"
PLAN = "8ae1747de6d4b261599865f46c9675ab09eb068c17c09de5f18d2ebfdc93e946"
# Independently authored equivalent to selecting left=-1 and right=1.
EXPECTED = """loom 1;
formula two_channel_gate;
input x:int64;
input y:int64;
let left=logic.greater@1.0.0(a=$inputs.x,b=-1);
let right=logic.greater@1.0.0(a=$inputs.y,b=1);
let pass=logic.and@1.0.0(a=$steps.left,b=$steps.right);
output pass=$steps.pass;
"""


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def unique(pairs):
    result = {}
    for key, value in pairs:
        assert key not in result
        result[key] = value
    return result


def checked_json(raw):
    assert raw.count(b"\n") == 1 and raw.endswith(b"\n")
    return json.loads(raw, object_pairs_hook=unique)


def main(cli, example):
    request = (example / "request.json").read_bytes()
    incumbent = (example / "incumbent.loom").read_bytes()
    assert sha(request) == REQUEST and sha(incumbent) == FORMULA

    with TemporaryDirectory(prefix="atomloom-grid-draft-check-") as tmp:
        root = Path(tmp)
        (root / "req.json").write_bytes(request)
        (root / "inc.loom").write_bytes(incumbent)
        (root / "manual.loom").write_text(EXPECTED, encoding="utf-8")

        def invoke(*args):
            return subprocess.run(
                [str(cli), *args], cwd=root, env={"HOME": tmp, "PATH": "/usr/bin:/bin"},
                stdin=subprocess.DEVNULL, capture_output=True, timeout=10,
            )

        def success(*args):
            process = invoke(*args)
            assert process.returncode == 0 and not process.stderr, process.stderr.decode()
            return process.stdout

        exact_report = success(
            "audit-int-literal-grid", "req.json", "inc.loom",
            "--expect-request", REQUEST, "--expect-file", FORMULA, "--expect-incumbent", PLAN,
        )
        report = checked_json(exact_report)
        assert tuple(row["correct"] for row in report["trials"]) == (1, 2, 2, 3)
        chosen = report["trials"][1]
        assert chosen["values"] == [-1, 1] and chosen["correct"] < report["trials"][3]["correct"]
        (root / "report.json").write_bytes(exact_report)
        args = [
            "draft-int-literal-grid", "req.json", "inc.loom", "report.json",
            "--expect-request", REQUEST, "--expect-file", FORMULA,
            "--expect-report", sha(exact_report), "--expect-incumbent", PLAN,
            "--first", "-1", "--second", "1",
        ]
        exact = success(*args)
        draft = checked_json(exact)
        assert set(draft) == {"schema", "status", "incumbent_plan", "values", "candidate_plan", "formula"}
        assert (draft["schema"], draft["status"], draft["incumbent_plan"], draft["values"]) == (
            1, "int_literal_grid_draft", PLAN, [-1, 1],
        )
        assert draft["candidate_plan"] == chosen["plan_hash"]
        canonical = json.dumps(draft["formula"], ensure_ascii=False, separators=(",", ":")).encode()
        assert b'"formula":' + canonical + b"}\n" == exact[exact.index(b'"formula":'):]
        (root / "draft.json").write_bytes(canonical)
        compiled = checked_json(success("contract", "draft.json"))
        manual = checked_json(success("contract-text", "manual.loom"))
        assert compiled == manual and compiled["plan_hash"] == draft["candidate_plan"]

        def refusal(argv, code):
            process = invoke(*argv)
            assert process.returncode != 0 and process.stdout == b""
            assert checked_json(process.stderr)["code"] == code

        for filename in ("req.json", "inc.loom", "report.json"):
            file = root / filename
            prior = file.read_bytes()
            file.write_bytes(prior + b"\n")
            refusal(args, "conflict")
            file.write_bytes(prior)
        stale = args.copy()
        stale[11] = "0" * 64
        refusal(stale, "conflict")
        missing = args.copy()
        missing[15] = "2"
        refusal(missing, "invalid_input")
        report["trials"][1]["plan_hash"] = report["trials"][2]["plan_hash"]
        forged = json.dumps(report, separators=(",", ":")).encode() + b"\n"
        (root / "report.json").write_bytes(forged)
        forged_args = args.copy()
        forged_args[9] = sha(forged)
        refusal(forged_args, "conflict")
        print("report_sha256=" + sha(exact_report))
        print("draft_formula_sha256=" + sha(canonical))
        print("chosen_plan=" + draft["candidate_plan"])
        print("draft: chosen non-winner (-1,1), detached compile parity, 6 refusals without stdout")


if __name__ == "__main__":
    if len(sys.argv) != 3:
        raise SystemExit("usage: python3 -IB check.py ATOMLOOM EXAMPLE_DIR")
    main(Path(sys.argv[1]).resolve(strict=True), Path(sys.argv[2]).resolve(strict=True))
