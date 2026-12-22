"""Replay a pinned independent LibreOffice/CSV synthetic corpus, offline."""
import argparse
import base64
import hashlib
import json
import subprocess
import tempfile
from pathlib import Path

PLAN = "d217c163c0a57e9ec2248ca98d40ff6c140d5a0a098262a489f860ab3f1218ba"
PINS = {
    "inventory.xlsx": "8aa61b218bb8c016c0897e1e33e202d5397946078f646a87f72635665d8d30fa",
    "ledger.csv": "3fbd8a9bfd1028b6958c35346c19cd0e3c7b33e15e0454c2740eab837d2f177b",
    "duplicate.csv": "9804ee749a310cf0ec2561c30bf9f505ce507d6c311c8b3a8198e38ddf6fb9a7",
    "oracle.json": "508fb6f89c81adf00b621b5dc840b71e5c3fcd44aa1a8faa099edbf8b42cdbe9",
}


def require(condition, message):
    if not condition:
        raise SystemExit(message)


def check(cli, fixture, example):
    raw = {}
    for name, pin in PINS.items():
        raw[name] = (fixture / name).read_bytes()
        require(hashlib.sha256(raw[name]).hexdigest() == pin, f"unexpected fixture bytes: {name}")
    formula = example / "flow.loom"
    require(hashlib.sha256(formula.read_bytes()).hexdigest() ==
            "7dab874149afa2efac304cfade777599f820b04dc0cc7cadef82fa664a346c06",
            "unexpected authored formula bytes")
    sample = {
        "archive_base64": base64.b64encode(raw["inventory.xlsx"]).decode("ascii"),
        "sheet_name": "BenchInventory",
        "first_data_row": 2,
        "last_data_row": 3,
        "worksheet_columns": json.loads((example / "worksheet-columns.json").read_bytes()),
        "ledger_csv": raw["ledger.csv"].decode("utf-8", "strict"),
    }

    def invoke(*args):
        return subprocess.run([cli, *args], stdin=subprocess.DEVNULL, capture_output=True,
                              timeout=12, check=False)

    def succeed(*args):
        proc = invoke(*args)
        require(proc.returncode == 0 and not proc.stderr, f"{args[0]} failed")
        return proc.stdout

    with tempfile.TemporaryDirectory(prefix="atomloom-xlsx-csv-independent-") as tmp:
        temp = Path(tmp)
        portable, inputs = temp / "flow.json", temp / "input.json"

        def write_inputs(fields):
            inputs.write_bytes(json.dumps(fields, ensure_ascii=False, separators=(",", ":")).encode("utf-8"))

        portable.write_bytes(succeed("compile-text", formula))
        contract = json.loads(succeed("contract-text", formula))
        require(contract.get("plan_hash") == PLAN and contract == json.loads(succeed("contract", portable)),
                "unexpected compiled plan/contract")
        write_inputs(sample)
        text = succeed("run-text", formula, "--input", inputs)
        detached = succeed("run", portable, "--input", inputs)
        # This oracle was frozen by the independent fixture author before native replay.
        require(text == detached and json.loads(text) == json.loads(raw["oracle.json"]), "golden mismatch")

        for name, update in [
            ("duplicate SKU", {"ledger_csv": raw["duplicate.csv"].decode("utf-8", "strict")}),
            ("unknown sheet", {"sheet_name": "NoSuchSheet"}),
            ("inverted range", {"first_data_row": 3, "last_data_row": 2}),
        ]:
            write_inputs(sample | update)
            rejected = invoke("run", portable, "--input", inputs)
            require(rejected.returncode and not rejected.stdout and
                    json.loads(rejected.stderr).get("code") == "invalid_input", f"expected refusal: {name}")

        write_inputs(sample | {"first_data_row": 99, "last_data_row": 99})
        empty = json.loads(succeed("run", portable, "--input", inputs))
        changes = empty.get("changes", [])
        require(empty.get("worksheet_member") == "xl/worksheets/sheet2.xml" and
                len(changes) == 3 and {row["id"] for row in changes} == {"000081", "000082", "000083"} and
                all(row["before"]["sku"] == row["id"] and row["after"] is None for row in changes),
                "empty selection must report only CSV-side entries")
    print("Independent XLSX/CSV: exact native parity; empty worksheet range is absence, not deletion.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("cli", type=Path)
    parser.add_argument("fixture_dir", type=Path)
    parser.add_argument("--example-dir", type=Path, default=Path(__file__).resolve().parent,
                        help="normally the directory containing this checker and flow.loom")
    args = parser.parse_args()
    check(args.cli.resolve(strict=True), args.fixture_dir.resolve(strict=True),
          args.example_dir.resolve(strict=True))
