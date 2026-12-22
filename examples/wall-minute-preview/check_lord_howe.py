"""Optional offline 2026 Lord Howe regression against installed TZif.

Usage: python3 check_lord_howe.py BUILT_ATOMLOOM FLOW_LOOM [LORD_HOWE_TZIF]
The oracle opens the specified local TZif (default macOS/Linux zone path).
No download, database discovery, timezone input to AtomLoom, or scheduler.
AtomLoom receives only explicit bounded offset segments covering the
candidate UTC minutes; its normal resolver still has no timezone importer.
"""
from datetime import datetime, timedelta, timezone
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
from zoneinfo import ZoneInfo

EPOCH = datetime(1970, 1, 1, tzinfo=timezone.utc)


def minute(text):
    elapsed = datetime.fromisoformat(text).replace(tzinfo=timezone.utc) - EPOCH
    return elapsed.days * 1440 + elapsed.seconds // 60


def offset_at(zone, utc):
    offset = (EPOCH + timedelta(minutes=utc)).astimezone(zone).utcoffset()
    assert offset is not None and offset.total_seconds() % 60 == 0
    return int(offset.total_seconds() // 60)


def observed_segments(zone, begin, end):
    results = []
    offset = offset_at(zone, begin)
    start = begin
    for utc in range(begin + 1, end):
        next_offset = offset_at(zone, utc)
        if offset != next_offset:
            results.append((start, utc, offset))
            start, offset = utc, next_offset
    results.append((start, end, offset))
    return results


def independent_instants(zone, date, wall_minute):
    lookup = datetime.fromisoformat(date) + timedelta(minutes=wall_minute)
    anchor = minute(date) + wall_minute
    return [
        u for u in range(anchor - 1440, anchor + 1441)
        if (EPOCH + timedelta(minutes=u)).astimezone(zone).replace(tzinfo=None) == lookup
    ]


def main(cli, flow, tzif):
    with tzif.open("rb") as stream:
        zone = ZoneInfo.from_file(stream, key="Australia/Lord_Howe")
    cases = [
        ("2026-04-05",105,"ambiguous",["2026-04-04T14:45","2026-04-04T15:15"],
         "2026-04-04T15:00",660,630),
        ("2026-10-04",135,"nonexistent",[],
         "2026-10-03T15:30",630,660),
        ("2026-10-04",150,"unique",["2026-10-03T15:30"],
         "2026-10-03T15:30",630,660),
    ]
    def run(*argv):
        result = subprocess.run([cli,*argv],capture_output=True,timeout=15)
        assert not result.returncode and not result.stderr, result.stderr
        return result.stdout
    with TemporaryDirectory(prefix="atomloom-lord-howe-") as scratch:
        root = Path(scratch)
        portable, inputs = root / "plan.json", root / "inputs.json"
        portable.write_bytes(run("compile-text",flow))
        for date,wall,status,anchors,transition,old,new in cases:
            left, right = minute(date)-2880, minute(date)+2880
            observed = observed_segments(zone,left,right)
            anchor = minute(transition)
            assert observed == [(left,anchor,old),(anchor,right,new)], observed
            instants = independent_instants(zone,date,wall)
            assert instants == list(map(minute,anchors)), instants
            if status == "ambiguous":
                assert instants[1]-instants[0] == 30
            if wall == 150:
                assert instants == [anchor]
            ports = {"dates":[date],"minute_of_day":wall,"utc_offsets":[
                 {"start_utc_minute":start,"end_utc_minute":end,"offset_minutes":offset}
                 for start,end,offset in observed]}
            inputs.write_text(json.dumps(ports), encoding="utf-8")
            expected = {"review":[{"date":date,"minute_of_day":wall,"status":status,"utc_minutes":instants}]}
            text = run("run-text",flow,"--input",inputs)
            assert text == run("run",portable,"--input",inputs)
            assert json.loads(text) == expected
            print(date, wall, status, instants)


if __name__ == "__main__":
    if len(sys.argv) not in (3,4):
        raise SystemExit(__doc__)
    main(Path(sys.argv[1]).resolve(strict=True), Path(sys.argv[2]).resolve(strict=True),
         Path(sys.argv[3]) if len(sys.argv)==4 else Path("/usr/share/zoneinfo/Australia/Lord_Howe"))
