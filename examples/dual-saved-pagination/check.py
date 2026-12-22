"""Synthetic stock text and portable saved-catalog pagination acceptance."""
from copy import deepcopy
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
SOURCE = HERE / "flow.loom"
PLAN = "9340cf9b1351890ec55631de37f97a1077264e9468896deee7aa9c1659703bc5"
A, B = "https://a.example.test/", "https://b.example.test/"


def call(*args, refused=False):
    result = subprocess.run([CLI, *args], capture_output=True, timeout=15)
    if refused:
        assert result.returncode == 1 and not result.stdout
        assert json.loads(result.stderr)["code"] in {"invalid_input", "conflict", "policy_denied"}
        assert b"private-capture-marker" not in result.stderr
        return None
    assert result.returncode == 0 and not result.stderr, result.stderr
    return result.stdout


def witness(start, graph, observations):
    """Independent traversal of separately declared expected links."""
    accepted = []
    rows = []
    cursor = start
    for turn in range(1, 5):
        if cursor not in graph:
            reason = "missing_capture"
            break
        accepted.append(cursor)
        rows.extend(row for row in observations if row["cursor"] == cursor)
        cursor = graph[cursor]
        if not cursor:
            reason = "end_of_capture"
            break
        if cursor in accepted:
            reason = "repeated_cursor"
            break
        if cursor not in graph:
            reason = "missing_capture"
            break
    else:
        reason = "limit"
    return {"rounds": turn, "reason": reason, "next_cursor": cursor, "positives": rows,
            "visited": [{"cursor": key} for key in accepted]}


def check(root):
    portable = root/"flow.loom.json"
    portable.write_bytes(call("compile-text", SOURCE))
    assert json.loads(call("contract-text", SOURCE))["plan_hash"] == PLAN
    assert json.loads(call("contract", portable))["plan_hash"] == PLAN
    compiled = json.loads(portable.read_bytes())
    parallel = next(node for node in compiled["entry"]["steps"] if node["id"] == "sources")
    assert parallel["use"] == "local.walk_source_a@1.0.0"
    assert parallel["control"] == {"op": "parallel", "workers": 2, "cases": {"source_b": "local.walk_source_b@1.0.0"}}
    walk = compiled["definitions"]["local.walk_saved_capture@1.0.0"]
    loop = next(node for node in walk["steps"] if node["id"] == "pagination")
    assert loop["use"] == "local.saved_capture_round@1.0.0"
    assert loop["control"] == {"op": "iterate", "iterations": 4}
    base = json.loads((HERE/"input.json").read_bytes())
    a_graph = {A+"p1": A+"p2", A+"p2": A+"p1"}
    b_graph = {B+"p1": B+"p2", B+"p2": ""}

    def run(body, ga=a_graph, gb=b_graph, refused=False):
        inp = root/"case.json"
        inp.write_text(json.dumps(body))
        text = call("run-text", SOURCE, "--input", inp, refused=refused)
        native = call("run", portable, "--input", inp, refused=refused)
        if refused:
            return
        assert text == native
        want = {name: witness(body[f"{side}_start"], graph, body[f"{side}_observations"])
                for side, graph, name in (("a", ga, "source_a"), ("b", gb, "source_b"))}
        assert json.loads(text) == want
        return want

    original = run(base)
    assert original["source_a"]["reason"] == "repeated_cursor" and original["source_a"]["positives"][0]["price"] == (1 << 63)-1
    assert original["source_b"]["reason"] == "end_of_capture" and original["source_b"]["rounds"] == 2
    go_missing = deepcopy(base)
    go_missing["a_pages"].pop()
    go_missing["a_observations"].pop(0)
    assert run(go_missing, {A+"p1": A+"p2"})["source_a"]["reason"] == "missing_capture"
    go_missing["a_start"] = A+"unknown"
    assert run(go_missing, {A+"p1": A+"p2"})["source_a"]["positives"] == []

    def chain(end):
        body = deepcopy(base)
        arrows = dict(zip((A+f"p{i}" for i in range(1,6)), [A+"p2",A+"p3",A+"p4",end,""]))
        body["a_pages"] = [{"cursor": key,"link": f'<{nxt}>; rel="next"' if nxt else ""} for key,nxt in arrows.items()]
        body["a_observations"] = [{"cursor":key,"id":f"card{i}","price":i+1} for i,key in enumerate(arrows)]
        return body, arrows

    for end, stop in ((A+"p5","limit"), ("","end_of_capture"), (A+"p2","repeated_cursor"), (A+"uncaptured","missing_capture")):
        body, graph = chain(end)
        a = run(body, graph)["source_a"]
        assert a["reason"] == stop and a["rounds"] == 4 and len(a["positives"]) == 4

    # Matching cursor text in both branch tables does not merge observations.
    isolated = deepcopy(base)
    isolated["b_start"] = A+"p1"
    isolated["b_pages"] = [{"cursor": A+"p1","link": ""}]
    isolated["b_observations"] = [{"cursor": A+"p1","id":"a1","price":1}]
    different = run(isolated, a_graph, {A+"p1":""})
    assert different["source_a"]["positives"][0]["price"] != different["source_b"]["positives"][0]["price"]

    for bad in ('<https://b.example.test/p2>; rel="next", <https://b.example.test/p3>; rel="next"',
                '<https://b.example.test/p2>; rel="next", <https://b.example.test/p2>; rel="next"',
                '</p2>; rel="next"', '<https://b.example.test/p2?q=1>; rel="next"',
                '<https://b.example.test/p2; rel="next"'):
        altered = deepcopy(base)
        altered["b_pages"].append({"cursor":B+"unvisited","link":bad})
        run(altered, refused=True)
    for key,row in (("b_pages",base["b_pages"][0]),("b_observations",base["b_observations"][0]),
                    ("b_observations",{"cursor":B+"not-captured","id":"foreign","price":1}),
                    ("b_observations",{"cursor":B+"p1","id":"bad","price":True}),
                    ("b_pages",{"cursor":B+"unused","link":"","secret":"private-capture-marker"})):
        altered = deepcopy(base)
        altered[key].append(row)
        run(altered, refused=True)
    print("Saved A/B catalogs: text and portable agree for repeat, terminal, missing and cap; every supplied capture is checked.")


if __name__ == "__main__":
    CLI = Path(sys.argv[1]).resolve(strict=True)
    with TemporaryDirectory(prefix="atomloom-dual-saved-pagination-") as tmp:
        check(Path(tmp))
