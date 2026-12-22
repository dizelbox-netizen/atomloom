"""Verify a frozen synthetic validation roster, not unseen-case generalization."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

DRAFTS = [
    ("identity", "let score = integer.add@1.0.0(left=$inputs.reading,right=0);"),
    ("square", "let score = integer.multiply@1.0.0(left=$inputs.reading,right=$inputs.reading);"),
    ("reverse", """let negative = integer.multiply@1.0.0(left=$inputs.reading,right=-1);
    let score = integer.add@1.0.0(left=$steps.negative,right=1);"""),
    ("double-reverse", """let negative = integer.multiply@1.0.0(left=$inputs.reading,right=-2);
    let score = integer.add@1.0.0(left=$steps.negative,right=2);"""),
    ("rejects", 'let score = integer.parse_decimal@1.0.0(text="not-a-number");'),
]
CONTRACT = {"description": "Synthetic unit calibration, no production inputs",
            "inputs": {"reading": "int64"}, "outputs": {"result": "int64"},
            "allow": ["integer.add@1.0.0", "integer.multiply@1.0.0", "integer.parse_decimal@1.0.0"]}
# Independent known control labels: both calibration reads should report zero.
VALIDATION = [{"case_id": "zero-source", "input": {"reading": 0}, "expected": {"result": 0}},
              {"case_id": "unit-source", "input": {"reading": 1}, "expected": {"result": 0}}]
CLASSES = [{"members": [0, 1]}, {"members": [2]}, {"members": [3]}]
WITNESSES = [{"left_class": 0, "right_class": 1, "case_index": 0},
             {"left_class": 0, "right_class": 2, "case_index": 0},
             {"left_class": 1, "right_class": 2, "case_index": 0}]


def verify(cli):
    with TemporaryDirectory(prefix="atomloom-validation-behavior-") as tmp:
        root = Path(tmp)
        def run(*args, deny=None):
            p = subprocess.run([cli, *args], cwd=root, capture_output=True, timeout=12)
            if deny:
                assert p.returncode != 0 and not p.stdout and deny in p.stderr, p.stderr
            else:
                assert p.returncode == 0 and not p.stderr, p.stderr
            return p.stdout

        contract, cases = root / "contract.json", root / "validation.json"
        contract.write_text(json.dumps(CONTRACT), encoding="utf-8")
        candidate_sources = []
        for name, body in DRAFTS:
            doc = root / (name + ".loom")
            doc.write_text(f"loom 1; formula {name}; input reading:int64; {body} output result=$steps.score;\n",
                           encoding="utf-8")
            portable = root / (name + ".json")
            portable.write_bytes(run("compile-text", doc))
            plan = json.loads(run("explain", portable))["hash"]
            candidate_sources.append((doc, portable, plan))
        cases.write_text(json.dumps(VALIDATION), encoding="utf-8")
        pin = hashlib.sha256(cases.read_bytes()).hexdigest()
        reports = []
        for form in [0, 1]:
            argv = ["audit-validation-behavior", contract, cases, "--expect-cases", pin]
            for row in candidate_sources:
                argv.extend(("--candidate", row[form], row[2]))
            result = run(*argv)
            reports.append(result)
        assert reports[0] == reports[1]
        report = json.loads(reports[0])
        assert report == {
            "status": "validation_behavior", "cases": 2, "classes": CLASSES, "witnesses": WITNESSES,
            "candidates": [
                {"status": "draft", "plan_hash": candidate_sources[0][2], "static_steps": 1,
                 "correct": 1, "wrong": 1, "failed": 0, "class": 0},
                {"status": "draft", "plan_hash": candidate_sources[1][2], "static_steps": 1,
                 "correct": 1, "wrong": 1, "failed": 0, "class": 0},
                {"status": "draft", "plan_hash": candidate_sources[2][2], "static_steps": 2,
                 "correct": 1, "wrong": 1, "failed": 0, "class": 1},
                {"status": "draft", "plan_hash": candidate_sources[3][2], "static_steps": 2,
                 "correct": 1, "wrong": 1, "failed": 0, "class": 2},
                {"status": "incomplete", "plan_hash": candidate_sources[4][2], "static_steps": 1,
                 "correct": 0, "wrong": 0, "failed": 2, "first_failed_case": 0},
            ],
        }, report
        run(*argv[:-1], "0" * 64, deny=b"conflict")
        cases.write_bytes(cases.read_bytes() + b"\n")
        run(*argv, deny=b"conflict")
        # Never supply this later independent discriminator to the audit.
        separate = root / "separate.json"
        separate.write_text('{"reading":2}', encoding="utf-8")
        assert [json.loads(run("run-text", row[0], "--input", separate))["result"]
                for row in candidate_sources[:2]] == [2, 4]
    print("Pinned validation: two observed aliases, three complete classes, one incomplete, later separate discriminator 2/4.")


if __name__ == "__main__":
    if len(sys.argv) != 2 or not Path(sys.argv[1]).is_absolute():
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    verify(Path(sys.argv[1]).resolve(strict=True))
