"""Independent minute-enumerating oracle over owned explicit offset fixtures."""
from datetime import datetime
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
EPOCH = datetime(1970, 1, 1)


def minute(iso):
    d = datetime.fromisoformat(iso) - EPOCH
    return d.days * 1440 + d.seconds // 60


def segment(start, end, offset):
    return {"start_utc_minute": minute(start), "end_utc_minute": minute(end), "offset_minutes": offset}


def fixture():
    return {"dates": ["2026-10-25", "2026-03-29", "2026-03-28", "2026-10-26"], "minute_of_day": 150,
            "utc_offsets": [segment("2026-03-25", "2026-03-29T01:45", 30),
                            segment("2026-03-29T01:45", "2026-10-25T01:45", 60),
                            segment("2026-10-25T01:45", "2026-10-30", 30)]}


def oracle(request):
    rows = []
    clock = request["minute_of_day"]
    for date in request["dates"]:
        wall = minute(date) + clock
        matches = []
        for utc in range(wall - 1440, wall + 1441):
            owners = [s for s in request["utc_offsets"] if s["start_utc_minute"] <= utc < s["end_utc_minute"]]
            assert len(owners) == 1
            if utc + owners[0]["offset_minutes"] == wall:
                matches.append(utc)
        rows.append({"date": date, "minute_of_day": clock,
                     "status": {0: "nonexistent", 1: "unique", 2: "ambiguous"}[len(matches)], "utc_minutes": matches})
    return {"review": rows}


def main(tool):
    sample = fixture()
    assert json.loads((HERE / "input.json").read_bytes()) == sample
    expected = oracle(sample)
    assert json.loads((HERE / "expected.json").read_bytes()) == expected
    assert [r["utc_minutes"] for r in expected["review"]] == [
        [minute("2026-10-25T01:30"), minute("2026-10-25T02:00")], [], [minute("2026-03-28T02:00")], [minute("2026-10-26T02:00")]]
    with TemporaryDirectory(prefix="atomloom-wall-preview-") as tmp:
        work = Path(tmp)
        source, portable, request = HERE/"flow.loom", work/"plan.json", work/"request.json"

        def native(*args):
            return subprocess.run([tool, *args], cwd=work, capture_output=True, timeout=15)

        def success(*args):
            p = native(*args)
            assert p.returncode == 0 and not p.stderr, args[0]
            return p.stdout

        portable.write_bytes(success("compile-text", source))
        assert success("contract-text", source) == success("contract", portable)

        def check(data, error=None):
            request.write_text(json.dumps(data), encoding="utf-8")
            forms = (("run-text", source), ("run", portable))
            if error:
                for mode, doc in forms:
                    p = native(mode, doc, "--input", request)
                    assert p.returncode == 1 and not p.stdout and json.loads(p.stderr)["code"] == error
                    assert b"synthetic-witness" not in p.stderr
            else:
                a, b = (success(mode, doc, "--input", request) for mode, doc in forms)
                assert a == b and json.loads(a) == oracle(data)

        check(sample)
        midnight = {"dates": ["1970-01-01"], "minute_of_day": 10,
                    "utc_offsets": [segment("1969-12-30","1970-01-03",35)]}
        assert oracle(midnight)["review"][0]["utc_minutes"] == [-25]
        check(midnight)
        noon_previous = dict(midnight, minute_of_day=1439, utc_offsets=[segment("1969-12-30","1970-01-03",-35)])
        assert oracle(noon_previous)["review"][0]["utc_minutes"] == [1474]
        check(noon_previous)
        check(dict(sample, dates=[]))
        check(dict(sample, utc_offsets=sample["utc_offsets"][1:]), "invalid_input")
        check(dict(sample, dates=sample["dates"]+["synthetic-witness"]), "invalid_input")
        check(dict(sample, minute_of_day=1440), "invalid_input")
        check(dict(sample, utc_offsets=sample["utc_offsets"]+[dict(segment("2026-10-30","2026-10-31",30), label="synthetic-witness")]), "invalid_input")
    print("Wall-minute preview: exact unique/gap/fold with 30-minute shifts, both UTC day crossings, four refusals and text/portable parity.")


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    main(Path(sys.argv[1]).resolve(strict=True))
