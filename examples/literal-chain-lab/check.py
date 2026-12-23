"""Native compile-only literal-chain candidates, existing experiment evidence."""
import argparse
import hashlib
import json
from pathlib import Path
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent
MAX = (1 << 63) - 1
MIN = -(1 << 63)


def sha(b):
    return hashlib.sha256(b).hexdigest()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("cli", type=Path)
    parser.add_argument("--expected-cli-sha256", required=True)
    args = parser.parse_args()
    cli = args.cli.resolve(strict=True)
    assert sha(cli.read_bytes()) == args.expected_cli_sha256

    def command(*argv, reject=False):
        r = subprocess.run([str(cli), *map(str, argv)], capture_output=True, timeout=20)
        if reject:
            assert r.returncode != 0 and not r.stdout, r
            return json.loads(r.stderr)["code"]
        assert r.returncode == 0 and not r.stderr, r
        return json.loads(r.stdout)

    goal = HERE / "goal.json"
    raw = goal.read_bytes()
    result = command("literal-chain-candidates", goal, "--expect-goal", sha(raw))
    assert set(result) == {"schema", "goal_sha256", "report"} and result["schema"] == 1 and result["goal_sha256"] == sha(raw)
    report = result["report"]
    assert set(report) == {"schema", "catalog_sha256", "search_states", "candidates"}
    assert report["schema"] == 1 and len(report["candidates"]) == 4 and report["search_states"] == 7
    candidates = report["candidates"]
    with tempfile.TemporaryDirectory(prefix="atomloom-literal-chain-proof-") as temp:
        temp = Path(temp)
        flags = []
        for i, c in enumerate(candidates):
            assert set(c) == {"id", "formula_sha256", "plan_sha256", "formula_json", "operations"}
            assert c["id"] == f"candidate{i+1}"
            doc = c["formula_json"].encode("utf-8")
            assert sha(doc) == c["formula_sha256"]
            f = json.loads(doc)
            assert f["inputs"] == {"value": "object"}
            expected_op = "object.get_int64@1.0.0" if i < 2 else "object.get_string@1.0.0"
            assert f["steps"][0]["use"] == expected_op
            assert f["steps"][0]["with"] == {"object":{"ref":"inputs.value"},
                                               "field":{"value":"reading" if i % 2 else "other"}}
            assert len(f["steps"]) == (1 if i < 2 else 2)
            if i >= 2:
                assert f["steps"][1]["use"] == "integer.parse_decimal@1.0.0"
                assert f["steps"][1]["with"] == {"text":{"ref":"steps.step1"}}
            path = temp / (c["id"]+".json")
            path.write_bytes(doc)
            contract = command("contract", path)
            assert contract["plan_hash"] == c["plan_sha256"]
            flags += ["--candidate", c["id"], str(path), c["formula_sha256"]]

        # Input order of the allowlist/pool does not alter canonical candidate evidence.
        g = json.loads(raw)
        g["allow"].reverse(); g["literals"].reverse()
        reordered = temp / "reordered.json"
        reordered.write_text(json.dumps(g))
        check = command("literal-chain-candidates", reordered, "--expect-goal", sha(reordered.read_bytes()))
        assert check["report"] == report
        assert command("literal-chain-candidates", goal, "--expect-goal", "0"*64, reject=True) == "conflict"
        for edits in (
            {"max_candidates":3},{"max_states":1},{"max_depth":4},
            {"literals":[{"kind":"int64","value":True}]},
            {"allow":["object.missing@1.0.0"]},
        ):
            path = temp/"bad.json"
            path.write_text(json.dumps(dict(json.loads(raw), **edits)))
            command("literal-chain-candidates",path,"--expect-goal",sha(path.read_bytes()),reject=True)

        # Only the independent existing evaluation command receives cases.
        artifact = temp / "experiment.json"
        selected = command("experiment-select",HERE/"experiment-spec.json",HERE/"validation.json",
                           *flags,"--out",artifact)
        selection = selected["selection"]
        assert selection["status"] == "selected" and selection["winner"] == "candidate4"
        assert selection["cases"] == 2
        scores = {s["id"]: (s["correct"],s["wrong"],s["failed"]) for s in selection["scores"]}
        assert scores == {"candidate1":(0,0,2),"candidate2":(0,0,2),
                          "candidate3":(0,2,0),"candidate4":(2,0,0)}
        pin = selected["artifact_sha256"]
        assert sha(artifact.read_bytes()) == pin
        evaluated = command("experiment-verify",artifact,pin,HERE/"holdout.json")
        assert evaluated["status"] == "passed" and evaluated["correct"] == 2
        assert evaluated["wrong"] == evaluated["failed"] == 0
        assert evaluated["winner"] == "candidate4" and evaluated["plan_sha256"] == candidates[3]["plan_sha256"]
        # The two equal-length getter/parse plans are indistinguishable on
        # equal fields. Add explicit contrasts, then verify a separately pinned
        # signed-boundary holdout. This measures supplied labels only.
        def case(name, t, reading, other):
            return {"id": name, "group": "family_"+name, "as_of_unix": t,
                    "input": {"value": {"reading": str(reading), "other": str(other)}},
                    "expected": {"result": reading}}

        def split(which, rows):
            return dict(schema=1, dataset="saved_readings", revision="v1",
                        split=which, cases=rows)

        def fixture(name, value):
            path = temp/name
            path.write_text(json.dumps(value))
            return path

        eq = [case("equal_a",10,10,10), case("equal_b",20,0,0)]
        contrasts = eq + [case("contrast_a",30,0,1), case("contrast_b",40,-1,0)]
        boundary = fixture("boundary.json", split("holdout", [
            case("boundary_a",100,MAX,11), case("boundary_b",101,MIN,12)]))
        base_spec = json.loads((HERE/"experiment-spec.json").read_bytes())
        specs = dict(base_spec, holdout_sha256=sha(boundary.read_bytes()))
        pair = [flags[i:i+4] for i in range(8,16,4)]
        tie_rows = fixture("tie.json", split("validation",eq))
        tie_spec = fixture("tie-spec.json",dict(specs,validation_sha256=sha(tie_rows.read_bytes())))
        tie_out = temp/"tie-artifact.json"
        tie = command("experiment-select",tie_spec,tie_rows, *pair[0],*pair[1],"--out",tie_out)
        reverse_tie = command("experiment-select",tie_spec,tie_rows,*pair[1],*pair[0],"--out",tie_out)
        assert tie["selection"]["status"] == reverse_tie["selection"]["status"] == "ambiguous"
        for reply in (tie,reverse_tie):
            assert "winner" not in reply["selection"] and "artifact_sha256" not in reply and not tie_out.exists()
            assert {r["id"]: r["correct"] for r in reply["selection"]["scores"]} == {"candidate3":2,"candidate4":2}
        contrast_rows = fixture("contrast.json",split("validation",contrasts))
        contrast_spec = fixture("contrast-spec.json",dict(specs,validation_sha256=sha(contrast_rows.read_bytes())))
        contrast_out = temp/"contrast-artifact.json"
        picked = command("experiment-select",contrast_spec,contrast_rows,*pair[1],*pair[0],"--out",contrast_out)
        assert picked["selection"]["status"] == "selected" and picked["selection"]["winner"] == "candidate4"
        assert {r["id"]: r["correct"] for r in picked["selection"]["scores"]} == {"candidate3":2,"candidate4":4}
        assert sha(contrast_out.read_bytes()) == picked["artifact_sha256"]
        boundary_result = command("experiment-verify",contrast_out,picked["artifact_sha256"],boundary)
        assert boundary_result["status"] == "passed" and boundary_result["correct"] == 2
        assert boundary_result["plan_sha256"] == candidates[3]["plan_sha256"]
        # Readable formula is independently runnable; exact signed boundaries.
        for text,want in [(str(MAX),MAX),(str(MIN),MIN)]:
            input_file = temp/"input.json"
            input_file.write_text(json.dumps({"value":{"reading":text,"other":"4"}}))
            assert command("run",temp/"candidate4.json","--input",input_file) == {"result":want}
        command("experiment-verify",artifact,"0"*64,HERE/"holdout.json",reject=True)
    print("PASS 4 exact canonical typed candidate documents, no selection in generator; pinned existing validation2/2 and holdout2/2; tie2/2 abstains in both orders, contrasts4/4 vs2/4, separate signed-boundary holdout2/2; exact signed boundaries; strict pin/limit/type refusals")


if __name__ == "__main__":
    main()
