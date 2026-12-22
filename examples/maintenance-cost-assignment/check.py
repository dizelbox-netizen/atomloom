"""Independent exhaustive weighted assignment oracle, offline stock CLI."""
import itertools
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
from time import monotonic

HERE = Path(__file__).resolve().parent
PIN = "85f3fc1157d88af4ae1fd23e0f5b1f2258bd5a1b7dfca33ca1b59931372f8858"
LEFT, RIGHT = ("a", "é"), ("a", "B", "z")
EDGES = list(itertools.product(LEFT, RIGHT))
ASSIGNMENTS = list(itertools.product((None, *RIGHT), repeat=len(LEFT)))


def require(ok, cause):
    if not ok:
        raise SystemExit(cause)


def optimum(costs):
    # Exhaust complete candidate set, including all partial assignments.
    best = (0, 0)
    for choices in ASSIGNMENTS:
        used = [slot for slot in choices if slot is not None]
        pairs = [(job, slot) for job, slot in zip(LEFT, choices) if slot is not None]
        if len(used) != len(set(used)) or any(pair not in costs for pair in pairs):
            continue
        best = min(best, (-len(pairs), sum(costs[pair] for pair in pairs)))
    return -best[0], best[1]


def check(binary, work):
    def call(*a, body=None, code=None):
        p = subprocess.run([binary, *a], cwd=work, input=body,
                           capture_output=True, timeout=30)
        if code:
            require(p.returncode == 1 and not p.stdout and json.loads(p.stderr)["code"] == code,
                    "Unexpected denial")
            return None
        require(p.returncode == 0 and not p.stderr, "Unexpected stock CLI failure")
        return p.stdout

    text, portable, inputs = (HERE / name for name in ("flow.loom", "flow.loom.json", "input.json"))
    require(call("compile-text", text) == portable.read_bytes(), "Portable formula bytes differ")
    require(json.loads(call("contract-text", text))["plan_hash"] == PIN, "Reviewed matching plan differs")
    actual = call("run-text", text, "--input", inputs)
    expected = json.loads((HERE / "expected.json").read_bytes())
    require(json.loads(actual) == expected and call("run", portable, "--input", inputs) == actual,
            "Weighted planning fixture or portable output differs")

    fixture = json.loads(inputs.read_bytes())
    occupied, greedy = set(), []
    # Sorted jobs choose the cheapest still-free declared slot.
    for job in sorted(fixture["jobs"]):
        choices = sorted((r["cost"], r["right"]) for r in fixture["eligibility"]
                         if r["left"] == job and r["right"] not in occupied)
        if choices:
            cost, slot = choices[0]
            greedy.append(cost)
            occupied.add(slot)
    require(len(greedy) == 2 and sum(greedy) == 91 and expected["assignment"]["total_cost"] == 4,
            "Greedy counterexample not exercised")

    packets, oracle = [], []
    for values in itertools.product((None, 0, 1, 2), repeat=len(EDGES)):
        costs = {edge: cost for edge, cost in zip(EDGES, values) if cost is not None}
        rows = [{"left": l, "right": r, "cost": c} for (l, r), c in costs.items()]
        best = optimum(costs)
        for left, right, edges in ((LEFT, RIGHT, rows), (LEFT[::-1], RIGHT[::-1], rows[::-1])):
            packets.append({"jobs": left, "slots": right, "eligibility": edges})
            oracle.append((costs, best))
    raw = "".join(json.dumps(d, ensure_ascii=False) + "\n" for d in packets).encode("utf-8")
    start = monotonic()
    data = call("run-jsonl", portable, "--expect-plan", PIN, "--max-records", str(len(packets)), body=raw)
    duration = monotonic() - start
    frames = [json.loads(line) for line in data.splitlines()]
    require(len(frames) == len(packets) + 1 and frames[-1] == {"type":"complete","records":len(packets)},
            "Missing complete weighted stream")
    prev = None
    for i, (frame, (costs, (count, total))) in enumerate(zip(frames[:-1], oracle)):
        require(set(frame) == {"type","index","outputs"} and frame["type"] == "record"
                and frame["index"] == i and set(frame["outputs"]) == {"assignment"}, "Wrong weighted frame")
        out = frame["outputs"]["assignment"]
        require(set(out) == {"pairs","total_cost","unmatched_left","unmatched_right"}, "Wrong weighted output")
        used_l, used_r = set(), set()
        for row in out["pairs"]:
            require(set(row) == {"left","right","cost"} and type(row["cost"]) is int
                    and costs.get((row["left"], row["right"])) == row["cost"]
                    and row["left"] not in used_l and row["right"] not in used_r, "Infeasible weighted pairing")
            used_l.add(row["left"])
            used_r.add(row["right"])
        require(len(out["pairs"]) == count and type(out["total_cost"]) is int
                and out["total_cost"] == sum(r["cost"] for r in out["pairs"]) == total,
                "Weighted objective differs from exhaustive oracle")
        require([p["left"] for p in out["pairs"]] == sorted(used_l,key=str.encode)
                and out["unmatched_left"] == sorted(set(LEFT)-used_l,key=str.encode)
                and out["unmatched_right"] == sorted(set(RIGHT)-used_r,key=str.encode),
                "Wrong weighted output ordering/coverage")
        if i % 2:
            require(out == prev, "Equivalent input order changed chosen assignment")
        prev = out
    bad = Path(work) / "invalid.json"
    for extra, code in (({**fixture["eligibility"][0], "cost": 0}, "invalid_input"),
                        ({"left":"vent-filter","right":"11:00","cost":1000000001},"limit")):
        bad.write_text(json.dumps(dict(fixture, eligibility=[*fixture["eligibility"],extra])),encoding="utf-8")
        call("run", portable, "--input", bad, code=code)
    print(f"Weighted matching: 4096 exhaustive weighted graphs, 8192 ordered/reversed receipts ({duration:.3f}s stock stream); greedy 91 vs minimum 4.")


if __name__ == "__main__":
    require(len(sys.argv) == 2 and Path(sys.argv[1]).is_absolute(),
            "usage: check.py /absolute/path/to/trusted/atomloom")
    with TemporaryDirectory(prefix="atomloom-weighted-matching-") as tmp:
        check(Path(sys.argv[1]).resolve(strict=True), Path(tmp))
