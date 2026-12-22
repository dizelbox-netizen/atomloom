"""Exercise the stock point-in-time join against an independent BEA oracle."""
from datetime import datetime
import json
from pathlib import Path
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent

# Compact oracle typed from the reviewed publication schedule, not the input
# fixture or the native join. Publication instants are UTC, not actual arrival.
VINTAGES = {
    "BEA25-31": ("2025-Q2", "2025-07-01T00:00:00Z", "2025-07-30T12:30:00Z", 30),
    "BEA25-35": ("2025-Q2", "2025-07-01T00:00:00Z", "2025-08-28T12:30:00Z", 33),
    "BEA25-40": ("2025-Q2", "2025-07-01T00:00:00Z", "2025-09-25T12:30:00Z", 38),
    "BEA25-48": ("2025-Q3", "2025-10-01T00:00:00Z", "2025-12-23T13:30:00Z", 43),
    "BEA26-04": ("2025-Q3", "2025-10-01T00:00:00Z", "2026-01-22T13:30:00Z", 44),
}
EXPECTED = (
    ("2025-Q2", 1753878599, None),
    ("2025-Q2", 1753878600, "BEA25-31"),
    ("2025-Q2", 1756384199, "BEA25-31"),
    ("2025-Q2", 1756384200, "BEA25-35"),
    ("2025-Q2", 1758803400, "BEA25-40"),
    ("2025-Q3", 1764252000, None),
    ("2025-Q3", 1766496599, None),
    ("2025-Q3", 1766496600, "BEA25-48"),
    ("2025-Q3", 1769088600, "BEA26-04"),
)


def require(ok, message):
    if not ok:
        raise SystemExit(message)


def unix(utc):
    return int(datetime.fromisoformat(utc.replace("Z", "+00:00")).timestamp())


def vintage(source_id):
    if source_id is None:
        return None
    quarter, anchor, publication, amount = VINTAGES[source_id]
    return {"quarter": quarter, "quarter_end_anchor_unix": unix(anchor),
            "publication_unix": unix(publication), "gdp_annualized_tenths_percent": amount,
            "source_id": source_id}


def check(cli, scratch):
    def call(*args):
        r = subprocess.run([cli, *args], cwd=scratch, stdin=subprocess.DEVNULL,
                           capture_output=True, timeout=15, check=False)
        require(r.returncode == 0 and not r.stderr, "Native command failed")
        return r.stdout

    source, sample = HERE / "flow.loom", HERE / "input.json"
    check_rows = [{"left": {"quarter": quarter, "decision_unix": t},
                   "right": vintage(source_id)} for quarter, t, source_id in EXPECTED]
    typed = call("run-text", source, "--input", sample)
    require(json.loads(typed) == {"known": check_rows}, "Exact as-of output disagreed")
    portable = scratch / "portable.json"
    portable.write_bytes(call("compile-text", source))
    require(call("run", portable, "--input", sample) == typed, "Text/portable bytes differ")

    # Reorder only decision rows to prove output preserves caller order even
    # when interleaving quarters and looking earlier after looking later.
    values = json.loads(sample.read_bytes())
    indexes = (8, 0, 7, 1, 6, 2, 5, 3, 4)
    shuffled = scratch / "interleaved-decisions.json"
    reordered = {**values, "decisions": [values["decisions"][i] for i in indexes]}
    shuffled.write_text(json.dumps(reordered), encoding="utf-8")
    require(json.loads(call("run-text", source, "--input", shuffled))
            == {"known": [check_rows[i] for i in indexes]}, "Decision order not preserved")
    require([r["right"]["gdp_annualized_tenths_percent"] >= 35 for r in check_rows[3:5]]
            == [False, True], "Illustrative threshold changed")


if __name__ == "__main__":
    require(len(sys.argv) == 2, "usage: check.py /absolute/path/to/trusted/atomloom")
    binary = Path(sys.argv[1]).resolve(strict=True)
    with tempfile.TemporaryDirectory(prefix="atomloom-bea-release-vintages-") as tmp:
        check(binary, Path(tmp))
    print("BEA vintages: nine reviewed UTC decisions, exact selected source records, no future/cross-quarter fallback.")
