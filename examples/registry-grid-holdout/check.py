"""Verify fictional registry candidates on separately pinned development/holdout."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
PINS = {
    "incumbent.loom": "fe91ef9958d7474a6e0f7636604f29d6e8738b07cfd19c9f76d2943505255146",
    "grid.json": "ff70b4e69ce59ba90e773fe6661fd914c51ccd5066682a69ebd647f891cc5fc6",
    "contract.json": "832e3926471f40237fa3d72b06fdc457011056dc94f20a6e84cdd3c8385a7263",
    "development.json": "ab0357b195dad5679980d79d82686b9725fd2e20cfd0133895d25e9a953ba4f9",
    "holdout.json": "1c85f15beb62ee08986cc3f9e82a5425a5d599f2697444347748cf12ba297fc1",
}
PLAN = "19a37fe2f762a8018fe29f47219e5ff9239121f582a4471695e8b50645e75d0a"
TRUTH = {"D1": (96, 1, True), "D2": (84, 4, True), "D3": (79, 6, False),
         "H1": (95, 2, True), "H2": (83, 5, False)}
IDS = ("pair_id", "left_id", "right_id")


def digest(data):
    return hashlib.sha256(data).hexdigest()


def fixture(name):
    raw = (HERE / name).read_bytes()
    assert digest(raw) == PINS[name]
    return raw


def check(binary, work):
    def put(name, raw):
        path = work / name
        path.write_bytes(raw)
        return path

    def call(*args, denied=None):
        result = subprocess.run(
            [str(binary), *map(str, args)], cwd=work, env={"PATH": "/usr/bin:/bin", "HOME": str(work)},
            stdin=subprocess.DEVNULL, capture_output=True, timeout=10,
        )
        if denied:
            assert result.returncode != 0 and not result.stdout
            assert json.loads(result.stderr)["code"] == denied
        else:
            assert result.returncode == 0 and not result.stderr, result.stderr
        return result.stdout

    source, request, contract, development = (
        put(name, fixture(name)) for name in ("incumbent.loom", "grid.json", "contract.json", "development.json")
    )
    rows = json.loads(development.read_bytes())
    grid = json.loads(request.read_bytes())
    # Grid cases omit the family metadata required by the split interface.
    assert grid["calibration"] == [{key: value for key, value in row.items() if key != "family"} for row in rows]
    assert grid["contract"] == json.loads(contract.read_bytes())
    assert json.loads(call("contract-text", source))["plan_hash"] == PLAN
    pins = ("--expect-request", PINS["grid.json"], "--expect-file", PINS["incumbent.loom"])
    audit_raw = call("audit-int-literal-grid", request, source, *pins, "--expect-incumbent", PLAN)
    audit = json.loads(audit_raw)
    assert audit["baseline"] == {"correct": 2, "failed": 0} and audit["runs"] == 15
    assert [(tuple(row["values"]), row["correct"], row["failed"]) for row in audit["trials"]] == [
        ((80, 2), 2, 0), ((80, 5), 3, 0), ((90, 2), 2, 0), ((90, 5), 2, 0),
    ]
    assert not {"winner", "candidate", "source", "draft"} & audit.keys()
    report = put("audit.json", audit_raw)
    drafts = {}
    for row in audit["trials"]:
        score, area = row["values"]
        raw = call(
            "draft-int-literal-grid", request, source, report, *pins, "--expect-report", digest(audit_raw),
            "--expect-incumbent", PLAN, "--first", score, "--second", area,
        )
        draft = json.loads(raw)
        assert draft["values"] == [score, area] and draft["candidate_plan"] == row["plan_hash"]
        formula = raw.partition(b',"formula":')[2][:-2]
        assert json.loads(formula) == draft["formula"]
        drafts[score, area] = put(f"candidate-{score}-{area}.json", formula), row["plan_hash"]
    assert drafts[90, 2][1] == PLAN
    candidate, candidate_plan = drafts[80, 5]

    # First open the holdout after the challenger has been pinned and drafted.
    holdout = put("holdout.json", fixture("holdout.json"))
    held = json.loads(holdout.read_bytes())
    assert [row["case_id"] for row in rows + held] == list(TRUTH)
    for row in rows + held:
        features = row["input"]
        label = row["case_id"]
        score, area, same = TRUTH[label]
        assert (features["score"], features["area_delta"]) == (score, area)
        assert row["expected"] == dict({key: features[key] for key in IDS}, candidate=same)

    args = (
        "compare-drafts-split", contract, source, candidate, development, holdout,
        "--expect-incumbent", PLAN, "--expect-candidate", candidate_plan, "--expect-contract", PINS["contract.json"],
        "--expect-regression", PINS["development.json"], "--expect-fresh", PINS["holdout.json"],
    )
    summary = json.loads(call(*args))
    def counts(split):
        part = summary[split]
        return (part["incumbent"]["correct"], part["candidate"]["correct"], part["improvements"], part["regressions"])

    assert counts("regression") == (2, 3, 1, 0)
    assert counts("fresh") == (2, 1, 0, 1)
    call(*args[:-1], "0" * 64, denied="conflict")

    stats = {}
    for pair, (path, _) in drafts.items():
        outcomes = []
        for suite in (rows, held):
            marked, true, false, correct = [], 0, 0, 0
            for row in suite:
                features = row["input"]
                label = row["case_id"]
                sample = put("sample.json", json.dumps(features).encode())
                result = json.loads(call("run", path, "--input", sample))
                predicted = features["score"] >= pair[0] and features["area_delta"] <= pair[1]
                assert result == dict({key: features[key] for key in IDS}, candidate=predicted)
                if predicted:
                    marked.append(label)
                    true += TRUTH[label][2]
                    false += not TRUTH[label][2]
                correct += predicted == TRUTH[label][2]
            outcomes.append((tuple(marked), true, false, correct))
        stats[pair] = outcomes
    ordinary = [(("D1",), 1, 0, 2), (("H1",), 1, 0, 2)]
    assert stats[90, 2] == stats[80, 2] == stats[90, 5] == ordinary
    assert stats[80, 5] == [(("D1", "D2"), 2, 0, 3), (("H1", "H2"), 1, 1, 1)]
    for name in PINS:
        fixture(name)
    print(f"baseline_plan={PLAN}\nchosen_plan={candidate_plan}\naudit_sha256={digest(audit_raw)}")
    print("development: baseline D1 (2/3); joint D1+D2 (3/3)")
    print("holdout: baseline H1 (2/2); joint H1+H2 (1/2), H2 false, no true gain")
    print("single relaxations match baseline; retain it under predeclared no-false rule")


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: python3 -IB check.py TRUSTED_ATOMLOOM")
    with TemporaryDirectory(prefix="atomloom-registry-grid-") as tmp:
        check(Path(sys.argv[1]).resolve(strict=True), Path(tmp))
