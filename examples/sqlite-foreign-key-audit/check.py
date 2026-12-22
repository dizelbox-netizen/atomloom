"""Independent, synthetic SQLite introspection and stock no-DB audit."""
from contextlib import closing
import json
from pathlib import Path
import sqlite3
import subprocess
import sys
from tempfile import TemporaryDirectory

cli = Path(sys.argv[1]).resolve(strict=True)
source = Path(__file__).with_name("flow.loom")
fixture = Path(__file__).with_name("expected.json")
columns = ("id", "seq", "parent", "from", "to", "on_update", "on_delete", "match")


def capture(action="CASCADE", reversed_order=False, renamed=False):
    """Only constant DDL for an isolated in-memory synthetic SQLite database."""
    assert action in ("CASCADE", "RESTRICT")
    owner_field = '" tenant "' if not renamed else '" tenant new "'
    base = 'FOREIGN KEY (' + owner_field + ', "код") REFERENCES " Catalog "("Group", "Item") ON DELETE ' + action
    implicit = 'FOREIGN KEY ("single") REFERENCES "KeyTable"'
    declarations = (implicit, base) if reversed_order else (base, implicit)
    with closing(sqlite3.connect(":memory:")) as db:
        db.executescript(
            'CREATE TABLE " Catalog "("Group" INTEGER, "Item" INTEGER, PRIMARY KEY("Group","Item"));'
            'CREATE TABLE "KeyTable"("id" INTEGER PRIMARY KEY);'
            'CREATE TABLE " Order "( ' + owner_field + ' INTEGER, "код" INTEGER, "single" INTEGER, '
            + ", ".join(declarations) + ');'
        )
        return [dict(zip(columns, row), child=" Order ") for row in db.execute('PRAGMA foreign_key_list(" Order ")')]


def run(*args, expect=None):
    out = subprocess.run([cli, *args], capture_output=True, timeout=15)
    if expect:
        assert out.returncode == 1 and not out.stdout, args[0]
        assert json.loads(out.stderr)["code"] == expect and b"secret-tail" not in out.stderr
        return None
    assert out.returncode == 0 and not out.stderr, (args[0], out.stderr)
    return out.stdout


before = capture()
reordered = capture(reversed_order=True)
after = capture("RESTRICT", reversed_order=True)
assert next(r["id"] for r in before if r["from"] == "код") != next(r["id"] for r in reordered if r["from"] == "код")
assert any(r["to"] is None and r["parent"] == "KeyTable" for r in after)
assert [r["seq"] for r in after if r["parent"] == " Catalog "] == [0, 1]
expected = json.loads(fixture.read_bytes())
with TemporaryDirectory(prefix="atomloom-sqlite-fk-") as tmp:
    d = Path(tmp)
    compiled = d / "formula.json"
    compiled.write_bytes(run("compile-text", source))
    inputs = d / "input.json"

    def pair(old, new, expect=None):
        inputs.write_text(json.dumps({"previous": old, "current": new}, ensure_ascii=False), encoding="utf-8")
        a = run("run-text", source, "--input", inputs, expect=expect)
        b = run("run", compiled, "--input", inputs, expect=expect)
        assert a == b
        return json.loads(a) if a is not None else None

    assert pair(before, after) == expected
    assert pair(before, list(reversed(reordered))) == {"changes": []}
    assert pair(before, before) == {"changes": []}
    rename = pair(before, capture(renamed=True))["changes"]
    assert [x["delta"] for x in rename] == [-1, 1]
    assert rename[0]["row"]["columns"][0]["from"] == " tenant "
    assert rename[1]["row"]["columns"][0]["from"] == " tenant new "
    implied = [r for r in before if r["parent"] == "KeyTable"]
    duplicate = [{**implied[0], "id": 481}]
    cmp = pair(before, before + duplicate)["changes"]
    assert cmp == [{"before":1,"after":2,"delta":1,"row":{"child":" Order ","parent":"KeyTable",
                   "columns":[{"from":"single","to":None}],"on_update":"NO ACTION","on_delete":"NO ACTION","match":"NONE"}}]
    pair(before, [r for r in after if not (r["parent"] == " Catalog " and r["seq"] == 0)], expect="invalid_input")
    pair(before, after + [{**after[-1], "private_sentinel": "secret-tail"}], expect="invalid_input")
    pair(before, after + [after[-1]], expect="invalid_input")
print("SQLite synthetic PRAGMA: composite order, renumbering, action changes, literal rename, implicit and duplicate references; exact text/portable parity.")
