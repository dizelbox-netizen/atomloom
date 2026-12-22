"""Independent fixed calendar dates and UTC-window oracle for the stock formula."""
from datetime import date, datetime, timedelta
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
EPOCH = datetime(1970, 1, 1)


def minutes(ts):
    d = datetime.fromisoformat(ts) - EPOCH
    return d.days * 1440 + d.seconds // 60


def segment(start, end, offset):
    return dict(start_utc_minute=minutes(start), end_utc_minute=minutes(end), offset_minutes=offset)


def fixture():
    return dict(dtstart="2026-03-28", window_start="2026-03-28", window_end="2026-10-26",
                schedule=dict(frequency="WEEKLY", interval=30, weekdays=[6, 7], count=4), exclude=[],
                minute_of_day=150, fold_policy="earlier", gap_policy="skip", utc_offsets=[
                    segment("2026-03-25", "2026-03-29T01:45", 30),
                    segment("2026-03-29T01:45", "2026-10-25T01:45", 60),
                    segment("2026-10-25T01:45", "2026-10-30", 30)])


def oracle(dates, inputs):
    rows = []
    for day in dates:
        if day in inputs["exclude"]:
            continue
        local = minutes(day) + inputs["minute_of_day"]
        utc = []
        for instant in range(local - 1440, local + 1441):
            rows_at_instant = [r for r in inputs["utc_offsets"] if r["start_utc_minute"] <= instant < r["end_utc_minute"]]
            assert len(rows_at_instant) == 1
            if instant + rows_at_instant[0]["offset_minutes"] == local:
                utc.append(instant)
        chosen = utc
        if len(utc) == 2:
            assert inputs["fold_policy"] in ("earlier", "later", "both")
            chosen = {"earlier": utc[:1], "later": utc[-1:], "both": utc}[inputs["fold_policy"]]
        if not utc:
            assert inputs["gap_policy"] == "skip"
        rows.append(dict(date=day, minute_of_day=inputs["minute_of_day"],
                         status={0:"nonexistent", 1:"unique", 2:"ambiguous"}[len(utc)], utc_minutes=utc,
                         selected_utc_minutes=chosen, decision="proposed" if chosen else "skipped_gap"))
    return {"review":rows}


def main(tool):
    stock_dates = ["2026-03-28", "2026-03-29", "2026-10-24", "2026-10-25"]
    sample = fixture()
    assert json.loads((HERE/"input.json").read_bytes()) == sample
    expected = oracle(stock_dates, sample)
    assert json.loads((HERE/"expected.json").read_bytes()) == expected
    assert [r["utc_minutes"] for r in expected["review"]] == [
        [minutes("2026-03-28T02:00")], [], [minutes("2026-10-24T01:30")],
        [minutes("2026-10-25T01:30"), minutes("2026-10-25T02:00")]]
    with TemporaryDirectory(prefix="atomloom-recurring-wall-") as tmp:
        tmp = Path(tmp)
        source, portable, request = HERE/"flow.loom", tmp/"portable.json", tmp/"request.json"
        def native(*args):
            return subprocess.run([tool, *args], cwd=tmp, capture_output=True, timeout=15)

        def success(*args):
            p = native(*args)
            if p.returncode or p.stderr:
                raise RuntimeError(f"Unexpected native failure: {args[0]}")
            return p.stdout

        portable.write_bytes(success("compile-text", source))
        assert success("contract-text", source) == success("contract", portable)

        def verify(inputs, dates=None, error_at=None):
            request.write_text(json.dumps(inputs), encoding="utf-8")
            forms = ("run-text", source), ("run", portable)
            if error_at:
                for mode, form in forms:
                    p = native(mode, form, "--input", request)
                    assert p.returncode == 1 and not p.stdout
                    report = json.loads(p.stderr)
                    assert report["code"] == "invalid_input"
                    assert report["node"] == error_at, report
                    assert b"unknown-policy-synthetic" not in p.stderr
            else:
                a, b = (success(mode, form, "--input", request) for mode, form in forms)
                assert a == b and json.loads(a) == oracle(dates, inputs)

        for policy in ("earlier", "later", "both"):
            verify(dict(sample, fold_policy=policy), stock_dates)
        verify(dict(sample, exclude=["2026-10-24"]), stock_dates)
        verify(dict(sample, fold_policy="reject"), error_at="review")
        verify(dict(sample, gap_policy="reject"), error_at="review")
        verify(dict(sample, exclude=["2026-03-29","2026-10-25"], gap_policy="reject",fold_policy="reject"),stock_dates)
        verify(dict(sample, window_end="2026-03-28"), [])
        verify(dict(sample, window_end="2026-03-28", fold_policy="unknown-policy-synthetic"), error_at="occurrences")
        verify(dict(sample, window_end="2026-03-28", gap_policy="unknown-policy-synthetic"), error_at="occurrences")
        short_table = [dict(sample["utc_offsets"][0], start_utc_minute=minutes("2026-03-28T02:30")),
                       *sample["utc_offsets"][1:]]
        verify(dict(sample, utc_offsets=short_table), error_at="evidence")
        dates64 = [(date(1970,1,1)+timedelta(days=i)).isoformat() for i in range(64)]
        bounded = dict(sample, dtstart="1970-01-01",window_start="1970-01-01",window_end="1970-03-10",
                       utc_offsets=[segment("1969-12-30","1970-03-11",0)])
        verify(dict(bounded, schedule=dict(frequency="DAILY", interval=1, count=64)),dates64)
        verify(dict(bounded, schedule=dict(frequency="DAILY", interval=1, count=65)),error_at="dates")
    print("Recurring wall review: exact four weekly dates, reviewed fold and gap policies, 64/65 cap, native text/portable parity.")


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    main(Path(sys.argv[1]).resolve(strict=True))
