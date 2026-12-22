from collections import defaultdict, deque
import json
from pathlib import Path
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
CLI = Path(sys.argv[1]).resolve(strict=True)
FIXTURE = json.loads((HERE / "input.json").read_bytes())


def run(*args):
    return subprocess.run([CLI, *args], capture_output=True, timeout=15, check=False)


def oracle(data):
    width = data["observations"]
    history = defaultdict(lambda: deque(maxlen=width))
    out = []
    for row in data["rows"]:
        station = row["station"]
        tail = history[(type(station), station)]
        tail.append(row["delta"])
        out.append({**row, "recent_delta": sum(tail) if len(tail) == width else None})
    return {"observations": out}


with tempfile.TemporaryDirectory(prefix="atomloom-rolling-sum-") as tmp:
    tmp = Path(tmp)
    flow, inputs = HERE / "flow.loom", HERE / "input.json"
    exact = run("run-text", flow, "--input", inputs)
    assert exact.returncode == 0
    portable = run("compile-text", flow)
    assert portable.returncode == 0
    formula = tmp / "flow.json"
    formula.write_bytes(portable.stdout)
    detached = run("run", formula, "--input", inputs)
    assert detached.returncode == 0 and detached.stdout == exact.stdout
    expected = oracle(FIXTURE)
    assert [r["recent_delta"] for r in expected["observations"]] == [
        None, None, None, None, 9223372036854775807, -9223372036854775808, 0, 0, -3,
    ]
    assert json.loads(exact.stdout) == expected

    bad = {"observations": 2, "rows": [{"station": "x", "delta": n} for n in (1, -1, 9223372036854775807, 1)]}
    bad_path = tmp / "malformed.json"
    bad_path.write_text(json.dumps(bad))
    failure = run("run-text", flow, "--input", bad_path)
    assert failure.returncode and not failure.stdout
    assert json.loads(failure.stderr)["code"] == "invalid_input"

# A second independent implementation on representable modest fixtures.
# SQLite SUM uses finite integers internally, so it is not an oracle for
# the extreme-window case above; Python's unbounded integers cover that.
sql = """
CREATE TABLE readings (n, station, delta);
INSERT INTO readings VALUES (0,'1',4),(1,1,5),(2,'1',-4),(3,1,2),(4,'1',0),(5,1,-8),(6,'1',9);
SELECT CASE WHEN count(*) OVER w = 3 THEN sum(delta) OVER w END AS score
FROM readings WINDOW w AS (PARTITION BY typeof(station), station ORDER BY n
                           ROWS BETWEEN 2 PRECEDING AND CURRENT ROW) ORDER BY n;
"""
result = subprocess.run(
    ["/usr/bin/sqlite3", "-batch", "-json", ":memory:"], check=True,
    input=sql.encode(), capture_output=True, timeout=10,
)
assert [row["score"] for row in json.loads(result.stdout)] == [None, None, None, None, 0, -1, 5]
print("Rolling station totals: exact signed extremes, zero vs null, typed keys, late overflow refusal")
