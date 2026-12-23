"""Offline exact native acceptance for explicit table-header alignment."""
import argparse
import copy
import csv
import hashlib
import io
import json
from pathlib import Path
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent


def load(name):
    return json.loads((HERE / name).read_text())


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("cli", type=Path)
    parser.add_argument("--expected-cli-sha256", required=True)
    args = parser.parse_args()
    cli = args.cli.resolve(strict=True)
    assert hashlib.sha256(cli.read_bytes()).hexdigest() == args.expected_cli_sha256

    def command(*argv):
        return subprocess.run([str(cli), *map(str, argv)], capture_output=True, timeout=10, check=False)

    def both(form, path, reject=False):
        a = command("run-text", HERE / (form + ".loom"), "--input", path)
        b = command("run", HERE / (form + ".loom.json"), "--input", path)
        if reject:
            assert a.returncode != 0 and b.returncode != 0 and not a.stdout and not b.stdout, (a, b)
            return
        assert a.returncode == b.returncode == 0, (a.stderr, b.stderr)
        assert a.stdout == b.stdout
        return json.loads(a.stdout)

    for form in ("flow", "audit"):
        compiled = command("compile-text", HERE / (form + ".loom"))
        assert compiled.returncode == 0 and json.loads(compiled.stdout) == load(form + ".loom.json")

    expected = load("expected.json")
    for prefix in ("", "header-only-"):
        result = both("flow", HERE / (prefix + "input.json"))
        assert result == load(prefix + "expected.json")
        print(prefix + "typed merge: exact text/JSON output")
    assert both("audit", HERE / "audit-input.json") == load("audit-expected.json")
    print("dirty header diagnostics: exact missing/unexpected/ambiguous and null mapping")
    original = load("input.json")
    with tempfile.TemporaryDirectory(prefix="al-header-alignment-") as tmp:
        path = Path(tmp) / "case.json"

        def refusal(name, change):
            case = copy.deepcopy(original)
            change(case)
            path.write_text(json.dumps(case))
            both("flow", path, reject=True)
            print(name + ": rejected without report")

        refusal("simultaneous synonyms", lambda x: x.update(left_csv="sku,product_code,qty,active\n0007,0007,1,true\n"))
        refusal("unknown column", lambda x: x.update(left_csv="sku,qty,active,other\nx,1,true,z\n"))
        refusal("missing column", lambda x: x.update(left_csv="sku,active\nx,true\n"))
        refusal("duplicate raw header", lambda x: x.update(left_csv="sku,qty,qty,active\nx,1,2,true\n"))
        refusal("case difference", lambda x: x.update(left_csv="SKU,qty,active\nx,1,true\n"))
        refusal("noncanonical integer", lambda x: x.update(left_csv="sku,qty,active\nx,001,true\n"))
        refusal("empty integer", lambda x: x.update(left_csv="sku,qty,active\nx,,true\n"))
        refusal("noncanonical boolean", lambda x: x.update(left_csv="sku,qty,active\nx,1,TRUE\n"))
        refusal("malformed row width", lambda x: x.update(left_csv="sku,qty,active\nx,1\n"))
        refusal("empty source", lambda x: x.update(left_csv=""))
        refusal("alias ownership collision", lambda x: x["columns"][1]["aliases"].append("id"))
        refusal("unsafe spreadsheet string", lambda x: x.update(left_csv="sku,qty,active\n=1,1,true\n"))

        case = copy.deepcopy(original)
        case["left_csv"] = 'sku,qty,active\n"",1,true\n"  spaced  ",0,false\nvalue\ufffd,2,true\n'
        path.write_text(json.dumps(case))
        report = both("flow", path)
        want = [{"id": "", "quantity": 1, "ready": True}, {"id": "  spaced  ", "quantity": 0, "ready": False}, {"id": "value\ufffd", "quantity": 2, "ready": True}] + expected["rows"][2:]
        assert report["rows"] == want
        actual = list(csv.reader(io.StringIO(report["csv"])))
        assert actual[1][0] == "" and actual[2][0] == "  spaced  " and actual[3][0] == "value\ufffd"
        print("present empty, whitespace and literal replacement-rune string cells preserved exactly")

        audit = load("audit-input.json")
        audit["headers"] = ["id", "id", "quantity", "ready"]
        path.write_text(json.dumps(audit))
        both("audit", path, reject=True)
        print("structurally invalid audit duplicate header refused")
    print("PASS: exact examples, schema drift refusals, typed field refusals, no silent column omission")


if __name__ == "__main__":
    main()
