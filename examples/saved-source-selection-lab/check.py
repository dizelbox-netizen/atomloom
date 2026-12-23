"""Replay this synthetic Lab fixture using a trusted, explicitly pinned offline CLI."""
import argparse
from collections import Counter
from copy import deepcopy
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent
INT64_MIN = -(1 << 63)
INT64_MAX = (1 << 63) - 1


def pin(raw):
    return sha256(raw).hexdigest()


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def oracle(data):
    """Independent oracle for this toy ID/reading schema, not a JSON Schema validator."""
    results = []
    required = {row["id"] for row in data["required"]}
    for source in data["catalog"]:
        records = json.loads(source["body"])
        counts = Counter(row["id"] for row in records)
        malformed_readings = sum(
            type(row["reading"]) is not int or not INT64_MIN <= row["reading"] <= INT64_MAX
            for row in records
        )
        duplicated = sum(n > 1 for n in counts.values())
        covered = len(required.intersection(counts))
        available = data["age_budget"] - int(source["age"][0]) - source["elapsed_seconds"]
        routes = json.loads(source["openapi"])["paths"]
        status_ok = source["status"] == 200
        responses = routes[source["path"]]["get"]["responses"]
        chosen = responses.get(str(source["status"]), {})
        media = source["content_type"][0].split(";")[0].strip().lower()
        media_ok = media == "application/json" and media in chosen.get("content", {})
        length_ok = int(source["content_length"][0]) == len(source["body"].encode("utf-8"))
        coverage_ok = covered >= data["min_covered"]
        results.append(dict(
            source=source["source"], operation_count=sum(len(methods) for methods in routes.values()),
            status_ok=status_ok, media_ok=media_ok, length_ok=length_ok,
            schema_issues=malformed_readings, duplicate_groups=duplicated, covered=covered,
            missing=len(required.difference(counts)), extra=len(counts.keys() - required),
            coverage_ok=coverage_ok, age_ok=available > 0, remaining_seconds=max(0, available),
            eligible=all((status_ok, media_ok, length_ok, not malformed_readings,
                          not duplicated, coverage_ok, available > 0)),
        ))
    eligible = [row for row in results if row["eligible"]]

    def score(row):
        return (row["covered"], row["remaining_seconds"])

    by_score = {s: i for i, s in enumerate(sorted({score(r) for r in eligible}, reverse=True), 1)}
    ranking = [dict(rank=by_score[score(row)], row=row) for row in sorted(eligible, key=score, reverse=True)]
    top = [row for row in ranking if row["rank"] == 1]
    decision = ("recommend_for_review" if len(top) == 1 else
                "abstain_tied" if top else "abstain_no_eligible")
    return dict(evidence=results, ranked=ranking, top_candidates=top, decision=decision)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("cli", type=Path)
    parser.add_argument("--expected-cli-sha256", required=True)
    args = parser.parse_args()
    cli = args.cli.resolve(strict=True)
    require(pin(cli.read_bytes()) == args.expected_cli_sha256, "CLI pin mismatch")
    source, portable, inp, workspace = (HERE / name for name in
                                       ("flow.loom", "flow.loom.json", "input.json", "workspace.json"))
    sample = json.loads(inp.read_bytes())
    saved = json.loads(workspace.read_bytes())
    require(set(saved) == {"format", "version", "formula", "inputs"} and
            saved["format"] == "atomloom.studio.workspace" and saved["version"] == 1 and
            saved["formula"].encode() == source.read_bytes() and
            saved["inputs"].encode() == inp.read_bytes(), "Workspace is not the exact editable pair")
    expected = oracle(sample)
    require(expected == json.loads((HERE / "expected.json").read_bytes()), "golden/oracle mismatch")
    require([r["row"]["source"] for r in expected["ranked"]] == ["complete-archive", "fresher-partial"],
            "wrong independent baseline")

    with tempfile.TemporaryDirectory(prefix="saved-source-review-") as td:
        work = Path(td)

        def cli_call(*params, invalid=False):
            p = subprocess.run([str(cli), *(str(x) for x in params)], cwd=work,
                               capture_output=True, timeout=20, check=False)
            if invalid:
                require(p.returncode == 1 and not p.stdout, f"{params[0]} did not refuse completely")
                require(b"local-canary" not in p.stderr, "raw invalid value leaked")
                return json.loads(p.stderr)["code"]
            require(not p.returncode and not p.stderr, f"{params[0]} failed unexpectedly")
            return p.stdout

        def replay(path, data):
            text = cli_call("run-text", source, "--input", path)
            other = cli_call("run", portable, "--input", path)
            require(text == other and json.loads(text) == oracle(data), "native result/oracle mismatch")
            return text

        require(cli_call("compile-text", source) == portable.read_bytes(), "portable artifact differs")
        raw_contract = cli_call("contract-text", source)
        require(raw_contract == cli_call("contract", portable), "portable contract differs")
        workspace_pin = pin(workspace.read_bytes())
        require(raw_contract == cli_call("check-workspace", workspace, "--expect-workspace", workspace_pin),
                "Workspace contract differs")
        plan = json.loads(raw_contract)["plan_hash"]
        baseline = replay(inp, sample)
        require(baseline == cli_call("run-workspace", workspace, "--expect-plan", plan,
                                     "--expect-workspace", workspace_pin), "Workspace replay differs")
        cli_call("check-workspace", workspace, "--expect-workspace", "0" * 64, invalid=True)
        cli_call("run-workspace", workspace, "--expect-plan", "0" * 64,
                 "--expect-workspace", workspace_pin, invalid=True)
        cases = {}
        tied = deepcopy(sample)
        tied_other = deepcopy(tied["catalog"][0])
        tied_other["source"] = "independent-tied-candidate"
        tied["catalog"].append(tied_other)
        cases["tie"] = (tied, "abstain_tied")
        none = deepcopy(sample)
        none["age_budget"] = 1
        cases["none"] = (none, "abstain_no_eligible")
        empty = deepcopy(sample)
        empty["catalog"] = []
        cases["empty"] = (empty, "abstain_no_eligible")
        permuted = deepcopy(sample)
        permuted["catalog"].reverse()
        cases["permuted"] = (permuted, "recommend_for_review")
        utf8 = deepcopy(sample)
        saved_body = utf8["catalog"][0]
        saved_body["body"] = saved_body["body"].replace("north", "nörth")
        saved_body["content_length"] = [str(len(saved_body["body"].encode("utf-8")))]
        utf8["required"][0]["id"] = "nörth"
        cases["utf8-bytes"] = (utf8, "recommend_for_review")
        for name, (data, decision) in cases.items():
            p = work / (name + ".json")
            p.write_text(json.dumps(data, ensure_ascii=False), encoding="utf-8")
            require(json.loads(replay(p, data))["decision"] == decision, f"{name} decision differs")
        for case in ("duplicate-source", "missing-route", "broken-json", "invalid-minimum"):
            data = deepcopy(sample)
            if case == "duplicate-source":
                data["catalog"].append(deepcopy(data["catalog"][0]))
            elif case == "missing-route":
                data["catalog"][0]["path"] = "/local-canary-not-declared"
            elif case == "broken-json":
                data["catalog"][0]["body"] = "[local-canary"
            else:
                data["min_covered"] = 4
            p = work / "bad.json"
            p.write_text(json.dumps(data), encoding="utf-8")
            a = cli_call("run-text", source, "--input", p, invalid=True)
            b = cli_call("run", portable, "--input", p, invalid=True)
            require(a == b, f"{case} refusal differed")
    print(f"PASS plan {plan}: six exact positive cases both DSL, Workspace parity; "
          "four whole refusals both DSL and two stale Workspace/plan refusals.")


if __name__ == "__main__":
    main()
