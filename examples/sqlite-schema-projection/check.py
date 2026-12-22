"""Run the offline formula against owned, entirely synthetic SQLite schemas."""
import json
from pathlib import Path
import sqlite3
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent

def capture(con, tables):
    rows = []
    for table in tables:
        for row in con.execute("SELECT * FROM pragma_table_xinfo(?)", (table,)):
            rows.append(dict(zip(("cid","name","type","notnull","dflt_value","pk","hidden"), row), table=table))
    return rows[::-1]

def main(binary):
    with sqlite3.connect(":memory:") as con:
        con.executescript("""CREATE TABLE "t:β" (
            "key part" INTEGER PRIMARY KEY,
            "old name" TEXT NOT NULL DEFAULT (upper('hi')),
            "virtual" TEXT GENERATED ALWAYS AS ("old name") VIRTUAL,
            "stored" TEXT GENERATED ALWAYS AS ("old name") STORED,
            "nil" DEFAULT NULL);
            CREATE TABLE "A" ("o""dd" BLOB);""")
        old = capture(con, ["t:β", "A"])
        con.execute('ALTER TABLE "A" ADD COLUMN "count" INTEGER DEFAULT 17')
        new = capture(con, ["t:β", "A"])
    expected_a = dict(id="1:Ao\"dd", table="A", name='o"dd', cid=0, type="BLOB",
                      notnull=0, dflt_value=None, pk=0, hidden=0)
    def col(name, cid, typ="", nn=0, dv=None, pk=0, hidden=0):
        return dict(id="4:t:β"+name, table="t:β", name=name, cid=cid, type=typ,
                    notnull=nn, dflt_value=dv, pk=pk, hidden=hidden)
    expected = [
        expected_a,
        col("key part",0,"INTEGER",pk=1),
        col("old name",1,"TEXT",nn=1,dv="upper('hi')"),
        col("virtual",2,"TEXT",hidden=2),
        col("stored",3,"TEXT",hidden=3),
        col("nil",4,dv="NULL"),
    ]
    added = dict(id="1:Acount", table="A", name="count", cid=1, type="INTEGER",
                 notnull=0, dflt_value="17", pk=0, hidden=0)
    with tempfile.TemporaryDirectory(prefix="atomloom-sqlite-schema-") as root:
        p = Path(root) / "inputs.json"
        def call(flow, inputs, reject=False):
            p.write_text(json.dumps(inputs, ensure_ascii=False),encoding="utf8")
            r = subprocess.run([binary, "run-text", HERE/flow, "--input", p],capture_output=True, timeout=10)
            if reject:
                assert r.returncode and not r.stdout and json.loads(r.stderr)["code"]=="invalid_input"
            else:
                assert r.returncode == 0, r.stderr
                return json.loads(r.stdout)
        assert call("flow.loom", {"rows":old}) == {"inventory":expected}
        assert call("flow.loom", {"rows":old[::-1]}) == {"inventory":expected}
        assert call("compare.loom", {"past":old, "current":new}) == {
            "changes":[{"id":added["id"],"before":None,"after":added}]}
        call("flow.loom", {"rows":old+[old[0]]}, reject=True)
        call("flow.loom", {"rows":old+[dict(old[0], cid=100,name="new",hidden=True)]}, reject=True)
    print("SQLite",sqlite3.sqlite_version,"independent exact schema projection, generated/default metadata and visible snapshot diff.")

if __name__ == "__main__":
    main(Path(sys.argv[1]).resolve(strict=True))
