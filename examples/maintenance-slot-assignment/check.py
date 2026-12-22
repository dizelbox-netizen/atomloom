"""Stock parity and exhaustive small-graph assignment oracle."""
import itertools
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
from time import monotonic

HERE = Path(__file__).resolve().parent
PLAN = "25f3b913f529aff617b06c6fda771408aa87ff9f08784248499847677b41b918"
LEFT = ["a", "b", "é"]
RIGHT = ["a", "B", "z"]
ALL_EDGES = list(itertools.product(LEFT, RIGHT))


def require(ok, diagnosis):
    if not ok:
        raise SystemExit(diagnosis)


def check(binary, work):
    source, portable, sample = (HERE / name for name in ("flow.loom", "flow.loom.json", "input.json"))

    def call(*args, payload=None, error=None):
        p = subprocess.run([binary, *args], cwd=work, input=payload, capture_output=True, timeout=25)
        if error is not None:
            require(p.returncode == 1 and not p.stdout and json.loads(p.stderr)["code"] == error,
                    "Expected a classified denial with no output")
            return None
        require(p.returncode == 0 and not p.stderr, "Unexpected native command failure")
        return p.stdout

    require(call("compile-text", source) == portable.read_bytes(), "Editable/portable formula differs")
    require(json.loads(call("contract-text", source))["plan_hash"] == PLAN, "Reviewed plan differs")
    expected = json.loads((HERE / "expected.json").read_bytes())
    require(json.loads(call("run-text", source, "--input", sample)) == expected
            and json.loads(call("run", portable, "--input", sample)) == expected, "Greedy-failure golden differs")
    input_doc = json.loads(sample.read_bytes())
    greedy_count, occupied = 0, set()
    for job in sorted(input_doc["jobs"]):
        available = sorted({
            row["right"] for row in input_doc["eligibility"] if row["left"] == job
        } - occupied)
        if available:
            occupied.add(available[0])
            greedy_count += 1
    require(greedy_count == 1 and len(expected["assignment"]["pairs"]) == 2,
            "Practical fixture does not distinguish first-fit from maximum matching")

    # Independent oracle enumerates every partial assignment, checking no
    # duplicates and that all nonempty choices name explicitly allowed edges.
    choices = list(itertools.product([None, *RIGHT], repeat=len(LEFT)))

    def optimal(allowed):
        best = 0
        for item in choices:
            used = [right for right in item if right is not None]
            if len(used) == len(set(used)) and all(
                right is None or (left, right) in allowed for left, right in zip(LEFT, item)
            ):
                best = max(best, len(used))
        return best

    cases, oracle = [], []
    for mask in range(1 << len(ALL_EDGES)):
        eligible = [edge for index, edge in enumerate(ALL_EDGES) if mask & (1 << index)]
        expected_size = optimal(set(eligible))
        for jobs, slots, edges in ((LEFT, RIGHT, eligible),
                                   (LEFT[::-1], RIGHT[::-1], eligible[::-1])):
            cases.append({"jobs": jobs, "slots": slots,
                          "eligibility": [{"left": a, "right": b} for a, b in edges]})
            oracle.append((set(eligible), expected_size))
    payload = "".join(json.dumps(case, ensure_ascii=False) + "\n" for case in cases).encode("utf-8")
    start = monotonic()
    raw = call("run-jsonl", portable, "--expect-plan", PLAN, "--max-records", str(len(cases)), payload=payload)
    elapsed = monotonic() - start
    frames = [json.loads(line) for line in raw.splitlines()]
    require(len(frames) == len(cases) + 1
            and frames[-1] == {"type":"complete","records":len(cases)}, "Wrong stream completion")
    previous = None
    for index, (frame, (allowed, size)) in enumerate(zip(frames[:-1], oracle)):
        require(set(frame) == {"type","index","outputs"} and frame["type"] == "record"
                and frame["index"] == index and set(frame["outputs"]) == {"assignment"},
                "Wrong native output frame")
        result = frame["outputs"]["assignment"]
        require(set(result) == {"pairs","unmatched_left","unmatched_right"}, "Wrong assignment fields")
        require(all(set(row) == {"left","right"} for row in result["pairs"]), "Wrong pair fields")
        pairs = [(row["left"], row["right"]) for row in result["pairs"]]
        used_l, used_r = {l for l, _ in pairs}, {r for _, r in pairs}
        require(len(pairs) == len(used_l) == len(used_r) == size and set(pairs) <= allowed,
                "Infeasible or nonmaximum graph assignment")
        require(pairs == sorted(pairs, key=lambda p: p[0].encode())
                and result["unmatched_left"] == sorted(set(LEFT)-used_l, key=str.encode)
                and result["unmatched_right"] == sorted(set(RIGHT)-used_r, key=str.encode),
                "Wrong pair/unmatched ordering or coverage")
        if index % 2:
            require(result == previous, "Reordering eligibility changed deterministic output")
        previous = result

    invalid = Path(work) / "invalid.json"
    original = input_doc["eligibility"]
    for extra in (original[0], {"left":"panel-test","right":"unknown"}):
        invalid.write_text(json.dumps(dict(input_doc, eligibility=[*original, extra])), encoding="utf-8")
        call("run", portable, "--input", invalid, error="invalid_input")
    print(f"Maintenance matching: 512 exhaustive graphs, 1024 ordered/reversed receipts ({elapsed:.3f}s stock stream); exact greedy witness.")


if __name__ == "__main__":
    require(len(sys.argv) == 2 and Path(sys.argv[1]).is_absolute(),
            "usage: check.py /absolute/path/to/trusted/atomloom")
    cli = Path(sys.argv[1]).resolve(strict=True)
    with TemporaryDirectory(prefix="atomloom-bipartite-") as work:
        check(cli, work)
