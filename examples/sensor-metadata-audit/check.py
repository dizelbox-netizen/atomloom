import csv
import io
import json
from pathlib import Path
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
CLI = Path(sys.argv[1]).resolve(strict=True)
INPUT = HERE / "input.json"
FLOW = HERE / "flow.loom"
expected = {
    "rows": 6, "groups": 3, "conflicting_groups": 2, "affected_rows": 5,
    "witnesses": [{"first_row": 0, "different_row": 3}], "truncated": True,
}


def run(*args):
    return subprocess.run([CLI, *args], check=True, capture_output=True, timeout=15).stdout


# Query only the fixed local fixture. The SQLite columns have no affinity.
# Explicit typeof provides a type-aware independent comparison.
fixture = json.loads(INPUT.read_bytes())
data = list(csv.reader(io.StringIO(fixture["text"])))[1:]
db_rows = [
    f"({idx},'{station}',{int(channel)},'{unit}',{int(scale)})"
    for idx, (station, channel, unit, scale) in enumerate(data)
]
assert all(station in {"north", "south"} and unit in {"C", "K", "Pa"} for station, _, unit, _ in data)
sql = """
CREATE TABLE sample(i,station,channel,unit,scale);
INSERT INTO sample VALUES
""" + ",".join(db_rows) + """;
WITH first AS (
  SELECT station, typeof(station) AS st, channel, typeof(channel) AS ct,
         min(i) AS first_row, count(*) AS n
  FROM sample GROUP BY station, st, channel, ct
), witnesses AS (
  SELECT first_row, n, (SELECT min(b.i) FROM sample AS b
      WHERE b.station IS f.station AND typeof(b.station)=f.st
        AND b.channel IS f.channel AND typeof(b.channel)=f.ct
        AND (b.unit IS NOT a.unit OR typeof(b.unit)!=typeof(a.unit)
          OR b.scale IS NOT a.scale OR typeof(b.scale)!=typeof(a.scale))) AS different_row
  FROM first AS f JOIN sample AS a ON a.i=f.first_row
)
SELECT first_row, n, different_row FROM witnesses ORDER BY first_row;
"""
query = subprocess.run(
    ["/usr/bin/sqlite3", "-batch", "-json", ":memory:"], input=sql.encode(),
    check=True, capture_output=True, timeout=10,
)
groups = json.loads(query.stdout)
conflicts = [g for g in groups if g["different_row"] is not None]
limit = fixture["max_witnesses"]
assert expected == {
    "rows": len(data), "groups": len(groups), "conflicting_groups": len(conflicts),
    "affected_rows": sum(g["n"] for g in conflicts), "truncated": len(conflicts) > limit,
    "witnesses": [{"first_row": g["first_row"], "different_row": g["different_row"]} for g in conflicts[:limit]],
}
authored = run("run-text", FLOW, "--input", INPUT)
with tempfile.TemporaryDirectory(prefix="atomloom-sensor-audit-") as tmp:
    portable = Path(tmp) / "flow.json"
    portable.write_bytes(run("compile-text", FLOW))
    detached = run("run", portable, "--input", INPUT)
assert authored == detached
assert json.loads(authored) == {"audit": expected}
print("Synthetic CSV/SQLite/native audit: 6 rows, 2 conflicting groups, exact capped witness")
