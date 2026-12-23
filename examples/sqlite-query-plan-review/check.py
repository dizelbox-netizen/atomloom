"""Offline saved EQP and local synthetic in-memory query-plan acceptance."""
import argparse
from collections import Counter
from pathlib import Path
import hashlib
import json
import sqlite3
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent


def kind(detail):
    for prefix, label in (("SCAN ", "scan"), ("SEARCH ", "search"),
                          ("USE TEMP B-TREE ", "temp_btree")):
        if detail.startswith(prefix):
            return label
    return "other"


def project(rows):
    by_id = {row["id"]: row for row in rows}
    assert len(by_id) == len(rows)
    out = []
    for row in rows:
        assert set(row) == {"id", "parent", "notused", "detail"}
        assert type(row["id"]) is int and row["id"] > 0
        assert type(row["parent"]) is int and row["parent"] >= 0
        assert type(row["notused"]) is int and type(row["detail"]) is str
        depth = 0
        seen = {row["id"]}
        parent = row["parent"]
        while parent != 0:
            assert parent in by_id and parent not in seen
            seen.add(parent)
            depth += 1
            parent = by_id[parent]["parent"]
        out.append(dict(row, depth=depth, kind=kind(row["detail"])))
    return out


def expected(data):
    before, after = project(data["baseline"]), project(data["candidate"])
    a = [(r["kind"], r["detail"]) for r in before]
    b = [(r["kind"], r["detail"]) for r in after]
    ca, cb = Counter(a), Counter(b)
    changes = [
        {"row": {"kind": pair[0], "detail": pair[1]}, "before": ca[pair],
         "after": cb[pair], "delta": cb[pair] - ca[pair]}
        for pair in dict.fromkeys(a + b) if ca[pair] != cb[pair]
    ]
    return {"baseline": before, "candidate": after, "changed_labels": changes}


def capture():
    db = sqlite3.connect(":memory:")
    try:
        db.execute("CREATE TABLE inventory(id INTEGER PRIMARY KEY, region TEXT NOT NULL, score INTEGER NOT NULL)")
        db.executemany("INSERT INTO inventory(region,score) VALUES (?,?)", [(str(i % 7), i) for i in range(50)])
        def rows():
            cursor = db.execute("EXPLAIN QUERY PLAN SELECT id FROM inventory WHERE region=? ORDER BY score", ("2",))
            names = tuple(d[0] for d in cursor.description)
            assert names == ("id", "parent", "notused", "detail")
            return [dict(zip(names, r, strict=True)) for r in cursor]
        baseline = rows()
        db.execute("CREATE INDEX region_score_idx ON inventory(region,score)")
        return {"baseline": baseline, "candidate": rows()}
    finally:
        db.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("cli", type=Path)
    parser.add_argument("--expected-cli-sha256", required=True)
    args = parser.parse_args()
    cli = args.cli.resolve(strict=True)
    assert hashlib.sha256(cli.read_bytes()).hexdigest() == args.expected_cli_sha256
    def command(*argv):
        return subprocess.run([str(cli), *map(str, argv)], capture_output=True, timeout=10, check=False)

    compile_result = command("compile-text", HERE / "flow.loom")
    assert compile_result.returncode == 0 and not compile_result.stderr
    assert json.loads(compile_result.stdout) == json.loads((HERE / "flow.loom.json").read_bytes())
    with tempfile.TemporaryDirectory(prefix="atomloom-sqlite-plan-review-") as temp:
        data_path = Path(temp) / "input.json"
        def both(data, *, reject=False):
            data_path.write_text(json.dumps(data, ensure_ascii=False, separators=(",", ":")), encoding="utf-8")
            a, b = (command("run-text", HERE / "flow.loom", "--input", data_path),
                    command("run", HERE / "flow.loom.json", "--input", data_path))
            if reject:
                assert a.returncode != 0 and b.returncode != 0 and not a.stdout and not b.stdout
                assert a.stderr == b.stderr
                return None
            assert a.returncode == b.returncode == 0 and not a.stderr and not b.stderr
            assert a.stdout == b.stdout
            result = json.loads(a.stdout)
            assert result == expected(data), result
            return result

        saved = json.loads((HERE / "input.json").read_bytes())
        assert both(saved) == json.loads((HERE / "expected.json").read_bytes())
        actual = capture()
        live = both(actual)
        print("SQLite", sqlite3.sqlite_version, "local memory detail labels:",
              [r["kind"] for r in live["baseline"]], "->", [r["kind"] for r in live["candidate"]])
        root = dict(id=1, parent=0, notused=0, detail="CO-ROUTINE q")
        child = dict(id=(1 << 63) - 1, parent=1, notused=-(1 << 63), detail="SCAN CONSTANT ROW")
        other = dict(id=7, parent=0, notused=0, detail="SEARCH t (x=?)")
        nested = {"baseline": [child, other, root], "candidate": [root, child, other]}
        result = both(nested)
        assert result["baseline"][0]["depth"] == 1 and result["changed_labels"] == []
        assert both({"baseline": [], "candidate": []})["baseline"] == []
        for bad in (
            [root, root],
            [dict(child, parent=5)],
            [dict(child, parent=child["id"])],
            [dict(root, parent=2), dict(root, id=2, parent=1)],
            [dict(root, id=0)],
            [dict(root, notused=True)],
            [dict(root, extra=0)],
            [dict(root, detail="x" * 2049)],
        ):
            both({"baseline": bad, "candidate": []}, reject=True)
    print("PASS saved/live synthetic, shuffled forest, empty, eight whole-result refusals; both DSL forms")


if __name__ == "__main__":
    main()
