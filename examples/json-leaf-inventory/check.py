import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
if len(sys.argv) != 4 or sys.argv[2] != "--expected-cli-sha256":
    raise SystemExit("usage: check.py /absolute/path/to/atomloom --expected-cli-sha256 SHA256")
cli = Path(sys.argv[1]).resolve(strict=True)
assert hashlib.sha256(cli.read_bytes()).hexdigest() == sys.argv[3]


def oracle(doc):
    def walk(value, parts):
        if isinstance(value, dict) and value:
            for k in sorted(value, key=lambda x: x.encode("utf-8")):
                yield from walk(value[k], parts + [k])
        elif isinstance(value, list) and value:
            for i, child in enumerate(value):
                yield from walk(child, parts + [str(i)])
        else:
            pointer = "".join("/" + p.replace("~", "~0").replace("/", "~1") for p in parts)
            kinds = {str: "string", int: "int64", bool: "bool", list: "array", dict: "object", type(None): "null"}
            yield {"pointer": pointer, "kind": kinds[type(value)], "value": value}
    leaves = list(walk(doc, []))
    return {"leaves": leaves, "text_fields": [r for r in leaves if r["kind"] == "string"]}


compile_run = subprocess.run([str(cli), "compile-text", str(HERE / "flow.loom")], capture_output=True, check=True, timeout=10)
assert json.loads(compile_run.stdout) == json.loads((HERE / "flow.loom.json").read_text())
fixture = json.loads((HERE / "input.json").read_text())
expected = json.loads((HERE / "expected.json").read_text())
assert oracle(json.loads(fixture["report_text"])) == expected


def check(text, valid=True):
    with tempfile.TemporaryDirectory() as tmp:
        inp = Path(tmp) / "input.json"
        inp.write_text(json.dumps({"report_text": text}, ensure_ascii=False))
        results = [
            subprocess.run([str(cli), mode, str(HERE / form), "--input", str(inp)],
                           capture_output=True, timeout=10)
            for mode, form in (("run-text", "flow.loom"), ("run", "flow.loom.json"))
        ]
        if valid:
            assert all(r.returncode == 0 for r in results)
            assert results[0].stdout == results[1].stdout
            assert json.loads(results[0].stdout) == oracle(json.loads(text))
        else:
            assert all(r.returncode != 0 and not r.stdout.strip() for r in results)


check(fixture["report_text"])
for doc in [
    {},
    {"": None, "~": {}, "/": [], "0": "007", "a.b": {"x": False}, "a": {"b": 0}},
    {"array": list(range(12)), "bounds": [-(2**63), 2**63 - 1], "nested": [{"é": "значение"}]},
]:
    check(json.dumps(doc, ensure_ascii=False))
for text in [
    '{"duplicate":1,"duplicate":2}',
    '{"fraction":1.5}',
    '{"too_large":9223372036854775808}',
    '[]',
    json.dumps({"too_many": [None] * 4097}),
    json.dumps({"~" * 1024: 1}),
]:
    check(text, False)
print("PASS: 4 exact inventories and 6 whole-result refusals in both formula forms")
