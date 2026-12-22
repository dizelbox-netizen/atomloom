"""Check the bundled telemetry formula through the local request handler."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

binary = Path(sys.argv[1]).resolve(strict=True)
folder = Path(__file__).resolve().parent
fixture = folder.parent / "telemetry-freshness"
source = folder / "board.loom"
values = json.loads((fixture / "input.json").read_bytes())
expected = json.loads((fixture / "expected.json").read_bytes())


def page(rows):
    header = (
        '<!doctype html><html lang="en"><head><meta charset="utf-8">'
        '<title>Telemetry freshness</title></head><body><main><h1>Telemetry freshness</h1>'
        '<table><caption>Observed, stale and unknown intervals</caption><thead><tr>'
    )
    cells = "".join(f'<th scope="col">{col}</th>' for col in ("From", "Until", "Status", "Value"))
    body = "</tr></thead><tbody>"
    for start, end, status, value in rows:
        if value is None:
            value = '<span aria-label="Null value">null</span>'
        body += f"<tr><td>{start}</td><td>{end}</td><td>{status}</td><td>{value}</td></tr>"
    return header + cells + body + "</tbody></table></main></body></html>"


with tempfile.TemporaryDirectory(prefix="atomloom-freshness-board-") as directory:
    work = Path(directory)

    def cli(*args):
        call = subprocess.run([binary, *args], cwd=work, stdin=subprocess.DEVNULL,
                              capture_output=True, timeout=20, check=True)
        assert not call.stderr
        return json.loads(call.stdout)

    def write(name, data):
        path = work / name
        path.write_text(json.dumps(data), encoding="utf-8")
        return path

    key = "demo.freshness.board@1.0.0"
    bundle = cli("compile-text", source)
    assert len(bundle["definitions"]) == 1
    app = write("app.json", {"schema": 1, "name": "freshness_board",
                           "operations": {key: bundle}, "routes": [
        {"method": "POST", "path": "/coverage", "use": key, "format": "json", "output": "report"},
        {"method": "POST", "path": "/report", "use": key, "format": "html", "output": "page"},
    ]})
    lock = write("app.lock.json", cli("app-lock", app))
    routes = cli("check-app", app)["routes"]
    assert len(routes) == 2 and routes[0]["plan"] == routes[1]["plan"]
    golden_page = page([(0, 2, "unobserved", None), (2, 5, "fresh", 17), (5, 8, "stale", None),
                        (8, 9, "fresh", 22), (9, 12, "fresh", 23)])
    direct = cli("run-text", source, "--input", fixture / "input.json")
    assert direct == {"page": golden_page, "report": expected}
    zero = {**values, "samples": []}
    no_readings = {"timeline": [{"start": 0, "end": 12, "state": "unobserved",
                                  "sample_time": None, "value": None}],
                   "coverage": {"fresh_ticks": "0", "stale_ticks": "0", "unobserved_ticks": "12"}}
    bad = {**values, "samples": [{"time": 2, "value": 17}, {"time": 2, "value": 18}]}
    cases = [
        ("/coverage", "json", values, 200, expected),
        ("/report", "html", values, 200, golden_page),
        ("/coverage", "json", zero, 200, no_readings),
        ("/report", "html", zero, 200, page([(0, 12, "unobserved", None)])),
        ("/coverage", "json", bad, 422, {"error": "invalid_input"}),
        ("/report", "json", bad, 422, {"error": "invalid_input"}),
    ]
    run = write("cases.json", {"schema": 1, "cases": [
        {"method": "POST", "target": path, "input": data, "status": status,
         "format": mode, "expected": result} for path, mode, data, status, result in cases
    ]})
    assert cli("replay-app", app, run, "--lock", lock) == {"passed": True, "cases": 6, "mismatches": []}
print("Freshness dashboard: one editable bundle, six local JSON/HTML route cases, no listener.")
