"""Independent synthetic acceptance for the editable snapshot field audit."""
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
SOURCE = HERE / "flow.loom"
FIXTURE = HERE / "input.json"
EXPECTED = HERE / "expected.json"


def native(cli, *argv, refusal=False):
    proc = subprocess.run([cli, *argv], capture_output=True, timeout=10)
    if refusal:
        if (proc.returncode != 1 or proc.stdout
                or json.loads(proc.stderr)["code"] != "invalid_input"):
            raise SystemExit("Expected full stock rejection without output")
    elif proc.returncode or proc.stderr:
        raise SystemExit("Unexpected stock formula failure")
    return proc.stdout


def compare(cli, flow, data, plan_path, expected):
    plan_path.write_bytes(native(cli, "compile-text", flow))
    loom = native(cli, "run-text", flow, "--input", data)
    portable = native(cli, "run", plan_path, "--input", data)
    if loom != portable or json.loads(loom) != expected:
        raise SystemExit("Exact portable/text parity or independent oracle failed")


def verify(cli, tmp):
    expected = json.loads(EXPECTED.read_bytes())
    portable = tmp / "portable.json"
    compare(cli, SOURCE, FIXTURE, portable, expected)
    edits = expected["field_edits"]
    # An independent fixture-review invariant: these transitions differ
    # only by presence; both JSON value slots are null for each.
    if ([(x["id"], x["field"], x["kind"]) for x in edits]
            != [("A", "price_minor", "changed"), ("A", "note", "added"),
                ("A", "available", "removed")]
            or (edits[0]["before"], edits[0]["after"])
            != (9223372036854775807, 9223372036854775806)
            or [(x["before_present"], x["before"], x["after_present"], x["after"])
                for x in edits[1:]] != [(False, None, True, None), (True, None, False, None)]):
        raise SystemExit("Golden does not encode the intended distinction")

    raw = SOURCE.read_text(encoding="utf-8")
    field_list = '["price_minor","note","available"]'
    if raw.count(field_list) != 1:
        raise SystemExit("Could not uniquely locate the declared field list")
    reordered = tmp / "reordered.loom"
    reordered.write_text(raw.replace(field_list, '["available","price_minor","note"]', 1),
                         encoding="utf-8")
    compare(cli, reordered, FIXTURE, tmp / "reordered.json",
            {"field_edits": [edits[2], edits[0], edits[1]]})

    invalid_fields = tmp / "invalid-fields.loom"
    invalid_fields.write_text(raw.replace(field_list, '["price_minor","price_minor"]', 1),
                              encoding="utf-8")
    invalid_fields_json = tmp / "invalid-fields.json"
    invalid_fields_json.write_bytes(native(cli, "compile-text", invalid_fields))
    native(cli, "run-text", invalid_fields, "--input", FIXTURE, refusal=True)
    native(cli, "run", invalid_fields_json, "--input", FIXTURE, refusal=True)

    bad = tmp / "invalid.json"
    for mutate in (
        lambda doc: doc["observed"].append({"id": "A", "price_minor": 12}),
        lambda doc: doc["observed"].append("not-a-record"),
    ):
        doc = json.loads(FIXTURE.read_bytes())
        mutate(doc)
        bad.write_text(json.dumps(doc), encoding="utf-8")
        native(cli, "run-text", SOURCE, "--input", bad, refusal=True)
        native(cli, "run", portable, "--input", bad, refusal=True)


if __name__ == "__main__":
    if len(sys.argv) != 2 or not Path(sys.argv[1]).is_absolute():
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    cli = Path(sys.argv[1]).resolve(strict=True)
    if not cli.is_file():
        raise SystemExit("AtomLoom CLI must be a file")
    with TemporaryDirectory(prefix="atomloom-snapshot-field-audit-") as tmp:
        verify(cli, Path(tmp))
    print("Snapshot field audit: exact field changes, missing/null distinction and no partial result on rejection.")
