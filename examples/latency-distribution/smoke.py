"""Verify one authored formula as locked JSON and HTML app views."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

binary = Path(sys.argv[1]).resolve(strict=True)
example = Path(__file__).resolve().parent
values = json.loads((example / "input.json").read_bytes())
expected = json.loads((example / "expected.json").read_bytes())["distribution"]


def page(rows):
    static = ('<!doctype html><html lang="en"><head><meta charset="utf-8">'
              '<title>Latency distribution</title></head><body><main><h1>Latency distribution</h1>'
              '<p>Out-of-range counts are available in the JSON report.</p>'
              '<table><caption>Latency bins (upper edges excluded)</caption><thead><tr>'
              '<th scope="col">From (ms)</th><th scope="col">Until (ms)</th><th scope="col">Samples</th>'
              '</tr></thead><tbody>')
    return static + "".join(f"<tr><td>{a}</td><td>{b}</td><td>{n}</td></tr>" for a, b, n in rows) + "</tbody></table></main></body></html>"


with tempfile.TemporaryDirectory(prefix="atomloom-latency-") as directory:
    work = Path(directory)

    def cli(*args):
        run = subprocess.run([binary, *args], cwd=work, stdin=subprocess.DEVNULL, capture_output=True,
                             timeout=20, check=True)
        assert not run.stderr
        return json.loads(run.stdout)

    def fixture(name, data):
        p = work / name
        p.write_text(json.dumps(data), encoding="utf-8")
        return p

    key = "demo.latency.board@1.0.0"
    plan = cli("compile-text", example / "board.loom")
    app = fixture("app.json", {"schema": 1, "name": "latency_board", "operations": {key: plan}, "routes": [
        {"method": "POST", "path": "/bins", "use": key, "format": "json", "output": "report"},
        {"method": "POST", "path": "/table", "use": key, "format": "html", "output": "page"},
    ]})
    lock = fixture("app.lock.json", cli("app-lock", app))
    assert len({entry["plan"] for entry in cli("check-app", app)["routes"]}) == 1
    shown = page([(0, 50, 2), (50, 100, 1), (100, 150, 1), (150, 300, 1)])
    assert cli("run-text", example / "board.loom", "--input", example / "input.json") == {"page": shown, "report": expected}
    nothing = {**values, "samples": []}
    wrong = {**values, "edges": [0, 0]}
    cases = [("/bins", "json", values, 200, expected), ("/table", "html", values, 200, shown),
             ("/table", "html", nothing, 200, page([(0, 50, 0), (50, 100, 0), (100, 150, 0), (150, 300, 0)])),
             ("/bins", "json", wrong, 422, {"error": "invalid_input"}),
             ("/table", "json", wrong, 422, {"error": "invalid_input"})]
    replay = fixture("cases.json", {"schema": 1, "cases": [
        {"method": "POST", "target": path, "input": data, "status": status, "format": mode, "expected": result}
        for path, mode, data, status, result in cases]})
    assert cli("replay-app", app, replay, "--lock", lock) == {"passed": True, "cases": 5, "mismatches": []}
print("One latency formula, same pinned plan; five JSON/HTML replay cases, no listener.")
