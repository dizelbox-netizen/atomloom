import json
from pathlib import Path
import subprocess
import sys

HERE = Path(__file__).resolve().parent
PIN = "53c03d7ddcddac515c1a9b15df2cdac5969217ea28bad3e2292b2f3902c9313f"


def main(cli):
    base = [cli, "fold-jsonl", HERE / "reducer.loom", "--expect-plan", PIN]
    seed = HERE / "initial.json"
    values = [-9223372036854775808, *range(9998), 9223372036854775807]
    rows = [{"reading": value, "anomaly": int(i % 31 == 0)} for i, value in enumerate(values)]
    dataset = b"\n".join(json.dumps(row).encode() for row in rows)

    def run(payload, *, pin=PIN, initial=seed, limit=10001):
        args = [*base[:-1], pin, "--initial", initial, "--max-records", str(limit)]
        return subprocess.run(args, input=payload, capture_output=True, timeout=40, check=False)

    reply = run(dataset)
    assert reply.returncode == 0 and not reply.stderr
    assert json.loads(reply.stdout) == {
        "records": 10000, "state": {
            "anomalies": sum(row["anomaly"] for row in rows),
            "count": len(rows), "last_reading": values[-1],
        },
    }
    assert json.loads(run(b"", limit=1).stdout) == {"records": 0, "state": json.loads(seed.read_bytes())}
    for result, code in (
        (run(dataset + b'\n{"reading":', limit=10001), "invalid_input"),
        (run(dataset, limit=9999), "limit"),
        (run(b"wrong", pin="0" * 64, initial=HERE / "not-a-fixture"), "conflict"),
    ):
        assert result.returncode and not result.stdout
        assert json.loads(result.stderr)["code"] == code
    print("Final-only JSONL fold: 10000 exact rows, 323 anomaly flags, no partial receipts")


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: check.py BUILT_ATOMLOOM")
    main(Path(sys.argv[1]).resolve(strict=True))
