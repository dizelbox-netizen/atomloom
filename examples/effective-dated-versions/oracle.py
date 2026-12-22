"""Independent finite scan for synthetic effective-dated version history."""
from itertools import combinations
from pathlib import Path
import json
import re
import sys

MIN, MAX = -(1 << 63), (1 << 63)-1


def reference(data):
    assert set(data) == {"points", "versions"}
    points, versions = data["points"], data["versions"]

    def verify(rows, shape, times, maximum):
        assert isinstance(rows, list) and len(rows) <= maximum
        seen = set()
        for row in rows:
            assert set(row) == set(shape)
            for field in ("id", "key"):
                assert isinstance(row[field], str) and re.fullmatch(r"[A-Za-z0-9_.-]{1,64}", row[field])
            assert row["id"] not in seen
            seen.add(row["id"])
            assert all(type(row[t]) is int and MIN <= row[t] <= MAX for t in times)

    verify(points, ("id", "key", "at"), ("at",), 16)
    verify(versions, ("id", "key", "start", "end", "label"), ("start", "end"), 32)
    for v in versions:
        assert v["start"] < v["end"]
        assert isinstance(v["label"], str) and len(v["label"].encode()) <= 128
    for a, b in combinations(versions, 2):
        assert a["key"] != b["key"] or max(a["start"], b["start"]) >= min(a["end"], b["end"])
    return {"review": [dict(p, matches=[v for v in versions if p["key"] == v["key"]
                                      and v["start"] <= p["at"] < v["end"]]) for p in points]}


if __name__ == "__main__":
    out = reference(json.loads(Path(sys.argv[1]).read_bytes()))
    if len(sys.argv) == 3:
        assert out == json.loads(Path(sys.argv[2]).read_bytes())
    else:
        print(json.dumps(out, indent=2, ensure_ascii=False, sort_keys=True))
