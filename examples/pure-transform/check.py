"""Offline stock CLI acceptance with hand-written synthetic CSV and expected output."""
import json
import subprocess
import sys
from pathlib import Path
from tempfile import TemporaryDirectory


def main(tool):
    fixtures = Path(__file__).resolve().parent
    source = fixtures / "flow.loom"
    input_path = fixtures / "input.json"
    expected = json.loads((fixtures / "expected.json").read_bytes())
    with TemporaryDirectory(prefix="atomloom-transform-") as tmp:
        work = Path(tmp)
        portable = work / "portable.json"
        rendered = work / "rendered.loom"

        def native(*args):
            return subprocess.run([tool, *args], cwd=work, capture_output=True, timeout=15)

        def success(*args):
            p = native(*args)
            if p.returncode or p.stderr:
                raise RuntimeError(f"Unexpected native failure in {args[0]}")
            return p.stdout

        portable.write_bytes(success("compile-text", source))
        rendered.write_bytes(success("render-text", portable))
        text_contract = success("contract-text", source)
        assert text_contract == success("contract", portable) == success("contract-text", rendered)
        assert json.loads(text_contract)["output_schema"]["required"] == ["rows"]
        result = success("run-text", source, "--input", input_path)
        assert result == success("run", portable, "--input", input_path)
        assert result == success("run-text", rendered, "--input", input_path)
        rows = json.loads(result)["rows"]
        assert json.loads(result) == expected
        assert len(rows) == 4 and rows[0] == rows[2] and rows.count(rows[0]) == 2
        assert rows[0]["id"] == 9223372036854775807 and rows[1]["description"] == ""

        wrong = work / "wrong.json"
        sample = json.loads(input_path.read_bytes())
        sample["batch_label"] = {"wrong_type": "synthetic-redaction-witness"}
        wrong.write_text(json.dumps(sample), encoding="utf-8")
        for mode, formula in (("run-text", source), ("run", portable)):
            p = native(mode, formula, "--input", wrong)
            assert p.returncode == 1 and not p.stdout
            assert json.loads(p.stderr)["code"] == "invalid_input"
            assert b"synthetic-redaction-witness" not in p.stderr
    print("TRANSFORM CSV: exact text/portable/rendered plan and result, order and duplicates retained, mistyped input refused.")


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    main(Path(sys.argv[1]).resolve(strict=True))
