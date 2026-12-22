"""Exercise generated SQLite statements against isolated, disposable databases."""
import json
from pathlib import Path
import sqlite3
import subprocess
import sys
import tempfile

fixture = Path(__file__).resolve().parent
binary = Path(sys.argv[1]).resolve(strict=True)
proc = subprocess.run([binary, "run-text", fixture / "flow.loom", "--input", fixture / "input.json"],
                      capture_output=True, timeout=15, check=False)
assert proc.returncode == 0 and not proc.stderr, proc.stderr.decode()
plan = json.loads(proc.stdout)["insert"]
assert plan == {
    "statement": 'INSERT INTO "order" ("id", "description", "ready") VALUES (?, ?, ?), (?, ?, ?)',
    "parameters": [-(1 << 63), "O'Neil; Киров", True, (1 << 63) - 1, None, False],
    "rows": 2,
}
with sqlite3.connect(":memory:") as database:
    database.execute('CREATE TABLE "order" (id INTEGER PRIMARY KEY, description TEXT, ready INTEGER)')
    database.execute(plan["statement"], plan["parameters"])
    assert database.execute('SELECT id, description, ready FROM "order" ORDER BY id').fetchall() == [
        (-(1 << 63), "O'Neil; Киров", 1), ((1 << 63) - 1, None, 0),
    ]
    with tempfile.TemporaryDirectory(prefix="atomloom-sql-select-") as directory:
        binding = Path(directory) / "query.json"

        def select(filters, offset):
            binding.write_text(json.dumps({"filters": filters, "limit": 1, "offset": offset}), encoding="utf-8")
            reply = subprocess.run([binary, "run-text", fixture / "select.loom", "--input", binding],
                                   capture_output=True, timeout=15, check=True)
            assert not reply.stderr
            result = json.loads(reply.stdout)["query"]
            return database.execute(result["statement"], result["parameters"]).fetchall()

        assert select([{"field": "id", "op": "ge", "value": -(1 << 63)}], 1) == [
            (-(1 << 63), "O'Neil; Киров", 1)]
        assert select([{"field": "description", "op": "is_null"}], 0) == [((1 << 63) - 1, None, 0)]
        assert select([{"field": "description", "op": "eq", "value": "O'Neil; Киров"}], 0) == [
            (-(1 << 63), "O'Neil; Киров", 1)]
    database.rollback()
    assert database.execute('SELECT count(*) FROM "order"').fetchone() == (0,)
# Use an independent process and a read-only connection to prove that
# only explicitly committed rows survive a close and reopen.
with tempfile.TemporaryDirectory(prefix="atomloom-sql-reopen-") as directory:
    root = Path(directory)
    path = root / "preview.sqlite3"
    query_input = root / "query.json"
    query_input.write_text(json.dumps({"filters": [], "limit": 2, "offset": 0}), encoding="utf-8")
    query_reply = subprocess.run([binary, "run-text", fixture / "select.loom", "--input", query_input],
                                 capture_output=True, timeout=15, check=True)
    assert not query_reply.stderr
    query = json.loads(query_reply.stdout)["query"]
    writer = sqlite3.connect(path)
    try:
        writer.execute('CREATE TABLE "order" (id INTEGER PRIMARY KEY, description TEXT, ready INTEGER)')
        writer.execute(plan["statement"], plan["parameters"])
        writer.commit()
        # First row is valid, second conflicts with a previously committed row.
        bad_input = root / "conflict.json"
        data = json.loads((fixture / "input.json").read_bytes())
        data["inventory"][0]["id"] = 42
        bad_input.write_text(json.dumps(data), encoding="utf-8")
        bad_reply = subprocess.run([binary, "run-text", fixture / "flow.loom", "--input", bad_input],
                                   capture_output=True, timeout=15, check=True)
        assert not bad_reply.stderr
        bad_plan = json.loads(bad_reply.stdout)["insert"]
        try:
            writer.execute(bad_plan["statement"], bad_plan["parameters"])
        except sqlite3.IntegrityError as failure:
            assert failure.sqlite_errorcode == sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY
        else:
            raise AssertionError("duplicate key accepted")
        # Before any explicit rollback, SQLite must already have undone the
        # partial statement. Extra rows are independently checked on reopen.
        assert writer.execute('SELECT id FROM "order" WHERE id = 42').fetchall() == []
        writer.rollback()
    finally:
        writer.close()
    reader = subprocess.run(
        [sys.executable, "-I", "-c", """
import json, sqlite3, sys
uri, query = sys.argv[1], json.loads(sys.stdin.read())
with sqlite3.connect(uri, uri=True) as database:
    print(json.dumps({
        "rows": database.execute(query["statement"], query["parameters"]).fetchall(),
        "total": database.execute('SELECT count(*) FROM "order"').fetchone()[0],
    }))
""", path.as_uri() + "?mode=ro"],
        input=json.dumps(query), text=True, capture_output=True, timeout=15, check=True,
    )
    assert not reader.stderr
    assert json.loads(reader.stdout) == {
        "rows": [[(1 << 63) - 1, None, 0], [-(1 << 63), "O'Neil; Киров", 1]],
        "total": 2,
    }
print("SQLite bound insert/select verified in memory and after durable reopen; rejected batch adds no rows.")


with tempfile.TemporaryDirectory(prefix="atomloom-sql-update-") as directory:
    file = Path(directory) / "update.json"
    file.write_text(json.dumps({
        "key": {"id": 1}, "expected": {"description": None, "ready": False},
        "replacement": {"description": "новая; цена", "ready": True}
    }), encoding="utf-8")
    update_reply = subprocess.run([binary, "run-text", fixture / "update.loom", "--input", file],
                                  capture_output=True, timeout=15, check=True)
    assert not update_reply.stderr
    change = json.loads(update_reply.stdout)["update"]
    with sqlite3.connect(":memory:") as db:
        db.execute('CREATE TABLE "order" (id INTEGER PRIMARY KEY, description TEXT, ready INTEGER)')
        db.executemany('INSERT INTO "order" VALUES (?, ?, ?)', [(1, None, 0), (2, None, 0)])
        db.commit()
        assert db.execute(change["statement"], change["parameters"]).rowcount == 1
        assert db.execute(change["statement"], change["parameters"]).rowcount == 0
        assert db.execute('SELECT id, description, ready FROM "order" ORDER BY id').fetchall() == [
            (1, "новая; цена", 1), (2, None, 0)]
        db.rollback()
        assert db.execute('SELECT description, ready FROM "order" WHERE id=1').fetchone() == (None, 0)
    # Demonstrate the host-side acceptance check when a destination schema
    # does not actually guarantee the requested anchor's uniqueness.
    with sqlite3.connect(":memory:") as db:
        db.execute('CREATE TABLE "order" (id INTEGER, description TEXT, ready INTEGER)')
        original = [(1, None, 0), (1, None, 0), (2, None, 0)]
        db.executemany('INSERT INTO "order" VALUES (?, ?, ?)', original)
        db.commit()
        db.execute("BEGIN IMMEDIATE")
        matched = db.execute(change["statement"], change["parameters"]).rowcount
        if matched == 1:
            db.commit()
        else:
            db.rollback()
        assert matched == 2
        assert db.execute('SELECT id, description, ready FROM "order" ORDER BY rowid').fetchall() == original
print("SQLite guarded update: one match, zero stale, two ambiguous; host rollback preserved all rows.")
