"""Run only the bundled synthetic graph in the supplied stock AtomLoom CLI."""
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory


ROOT = Path(__file__).resolve().parent


def oracle(graph):
    start, goal = graph["start"], graph["target"]
    for node in graph["nodes"]:
        assert set(node) == {"id", "duration"}
    ids = {node["id"] for node in graph["nodes"]}
    if len(ids) != len(graph["nodes"]) or start not in ids or goal not in ids:
        raise ValueError("bad fixture graph")
    links = set()
    for edge in graph["edges"]:
        pair = (edge["from"], edge["to"])
        if set(edge) != {"from", "to"} or not set(pair) <= ids or pair in links:
            raise ValueError("bad fixture edge")
        links.add(pair)

    def paths(prefix):
        if prefix[-1] == goal:
            yield prefix
            return
        for a, b in links:
            if a == prefix[-1] and b not in prefix:
                yield from paths((*prefix, b))

    all_paths = list(paths((start,)))
    witness = min(all_paths, key=lambda p: (len(p), p), default=())
    common = sorted(set.intersection(*(set(path[1:-1]) for path in all_paths))) if all_paths else []
    return {
        "shortest": {"found": bool(witness), "path": list(witness), "hops": max(0, len(witness) - 1)},
        "all_routes": {"reachable": bool(witness), "required": common},
    }


def check(binary):
    flow, input_path, workspace = (ROOT / n for n in ("flow.loom", "input.json", "workspace.json"))
    graph = json.loads(input_path.read_bytes())
    assert oracle(graph) == {
        "shortest": {"found": True, "path": ["s", "X", "R", "t"], "hops": 3},
        "all_routes": {"reachable": True, "required": ["R"]},
    }
    ws = workspace.read_bytes()
    decoded = json.loads(ws)
    assert decoded == {"format": "atomloom.studio.workspace", "version": 1,
                       "formula": flow.read_bytes().decode(), "inputs": input_path.read_bytes().decode()}
    ws_pin = sha256(ws).hexdigest()
    with TemporaryDirectory(prefix="atomloom-graph-dependency-audit-") as directory:
        work = Path(directory)

        def call(*args, failure=None):
            response = subprocess.run([binary, *args], cwd=work, capture_output=True, timeout=10)
            if failure is None:
                assert response.returncode == 0 and not response.stderr, (args[0], response.stderr)
                return response.stdout
            assert response.returncode == 1 and not response.stdout, args[0]
            assert json.loads(response.stderr)["code"] == failure, args[0]

        portable = work / "flow.json"
        portable.write_bytes(call("compile-text", flow))
        contract = json.loads(call("contract-text", flow))
        assert contract == json.loads(call("contract", portable))
        assert contract == json.loads(call("check-workspace", workspace, "--expect-workspace", ws_pin))

        for label, value in [
            ("original", graph),
            ("permuted", dict(graph, nodes=graph["nodes"][::-1], edges=graph["edges"][::-1])),
            ("identity", dict(graph, target="s")),
            ("disconnected", dict(graph, start="t", target="s")),
        ]:
            current = work / f"{label}.json"
            current.write_text(json.dumps(value))
            raw = call("run-text", flow, "--input", current)
            assert raw == call("run", portable, "--input", current)
            assert json.loads(raw) == oracle(value), label
            if label == "original":
                assert raw == call("run-workspace", workspace, "--expect-plan", contract["plan_hash"],
                                   "--expect-workspace", ws_pin)

        malformed = dict(graph, target="s", edges=graph["edges"] + [{"from": "t", "to": "unlisted"}])
        try:
            oracle(malformed)
        except ValueError:
            pass
        else:
            raise AssertionError("oracle should reject unknown tail")
        bad = work / "bad.json"
        bad.write_text(json.dumps(malformed))
        call("run-text", flow, "--input", bad, failure="invalid_input")
        call("run", portable, "--input", bad, failure="invalid_input")
        print("PASS graph dependency audit:", contract["plan_hash"])


if __name__ == "__main__":
    check(Path(sys.argv[1]).resolve(strict=True))
