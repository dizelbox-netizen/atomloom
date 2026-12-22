"""Run the imported synthetic graph and its early rejections through the built CLI."""
import json
from pathlib import Path
import subprocess
import sys

cli, fixture, work = map(Path, sys.argv[1:])
formula = fixture / "flow.loom.json"
source = fixture / "input.json"


def run(inputs):
    return subprocess.run([cli, "run", formula, "--input", inputs],
                          capture_output=True, timeout=15)


passed = run(source)
if passed.returncode or passed.stderr or json.loads(passed.stdout) != json.loads((fixture / "expected.json").read_bytes()):
    raise SystemExit("Typed synthetic graph did not match the independently specified result")
original = json.loads(source.read_bytes())
for name, edge in (("unknown", "ship,missing\n"), ("cycle", "ship,plan\n")):
    invalid = dict(original, edge_csv=original["edge_csv"] + edge)
    file = work / f"imported-graph-{name}.json"
    file.write_text(json.dumps(invalid), encoding="utf-8")
    failed = run(file)
    if failed.returncode != 1 or failed.stdout or json.loads(failed.stderr).get("code") != "invalid_input":
        raise SystemExit(f"Graph {name} was not rejected with a clean structured error")
print("Imported workbench: schema drift, 4 ready batches, critical duration 14; missing target and cycle rejected.")
