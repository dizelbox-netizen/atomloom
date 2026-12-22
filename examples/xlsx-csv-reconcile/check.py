"""Verify editable and portable CLI against an independent synthetic result."""
import json
import subprocess
import sys
from pathlib import Path
from tempfile import TemporaryDirectory

here = Path(__file__).resolve().parent
binary = Path(sys.argv[1]).resolve(strict=True)
source = here / "flow.loom"
upstream = here.parent / "libreoffice-worksheet"
def lets(path):
    return [line for line in path.read_text(encoding="utf8").splitlines() if line.startswith("let ")]
assert lets(source)[:7] == lets(upstream / "flow.loom")
fixture = json.loads((upstream / "input.json").read_bytes())
fixture.update(first_data_row=2, last_data_row=2,
               ledger_csv=(here / "ledger.csv").read_text(encoding="utf8"),
               worksheet_columns=json.loads((here / "worksheet-columns.json").read_bytes()))
expected = json.loads((here / "expected.json").read_bytes())

with TemporaryDirectory(prefix="atomloom-xlsx-csv-") as scratch:
    scratch = Path(scratch)
    inputs, portable = scratch / "inputs.json", scratch / "portable.json"

    def run(*args):
        return subprocess.run([binary, *args], cwd=scratch, capture_output=True,
                              stdin=subprocess.DEVNULL, timeout=20)

    compiled = run("compile-text", source)
    assert compiled.returncode == 0 and not compiled.stderr, compiled.stderr
    portable.write_bytes(compiled.stdout)

    def proof(data, failure_node=None):
        inputs.write_text(json.dumps(data, ensure_ascii=False), encoding="utf8")
        results = [run("run-text", source, "--input", inputs),
                   run("run", portable, "--input", inputs)]
        if failure_node:
            for result in results:
                assert result.returncode == 1 and not result.stdout
                assert json.loads(result.stderr)["node"] == failure_node, result.stderr
        else:
            assert all(result.returncode == 0 and not result.stderr for result in results)
            assert results[0].stdout == results[1].stdout
            assert json.dumps(json.loads(results[0].stdout), sort_keys=True) == json.dumps(expected, sort_keys=True)

    proof(fixture)
    proof({**fixture, "ledger_csv": fixture["ledger_csv"].replace("sku,", "SKU,", 1)}, "ledger_header")
    proof({**fixture, "ledger_csv": fixture["ledger_csv"] + fixture["ledger_csv"].splitlines()[1] + "\n"}, "changes")
    proof({**fixture, "worksheet_columns": [{**col, "name": "code"} if col["name"] == "sku" else col
                                            for col in fixture["worksheet_columns"]]}, "changes")
print("XLSX/CSV editable and portable results match exactly; wrong header and duplicate/missing keys returned no output.")
