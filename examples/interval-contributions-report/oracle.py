"""Independent exact integer oracle for the synthetic interval report."""
import json
from pathlib import Path
import sys

MAX = (1 << 63) - 1


def independent_report(data):
    origin, width = data["origin"], data["width"]
    fragments = []
    by_source = {}
    by_window = {}
    for row in data["rows"]:
        start, end = row["start"], row["end"]
        bucket = start - ((start-origin) % width)
        while bucket < end:
            lo, hi = max(start, bucket), min(end, bucket+width)
            n = hi-lo
            fragments.append(dict(id=row["id"], bucket_start=bucket, start=lo, end=hi, duration=n))
            for groups, key, label in ((by_source, row["id"], "source_key"),
                                       (by_window, bucket, "window_key")):
                item = groups.setdefault(key, {label:[key], "contributed_ticks":0, "fragment_count":0})
                item["contributed_ticks"] += n
                if item["contributed_ticks"] > MAX:
                    raise OverflowError
                item["fragment_count"] += 1
            bucket += width
    return dict(fragments=fragments, by_source=list(by_source.values()), by_window=list(by_window.values()))


if __name__ == "__main__":
    data = json.loads(Path(sys.argv[1]).read_bytes())
    out = independent_report(data)
    if len(sys.argv) == 3:
        assert out == json.loads(Path(sys.argv[2]).read_bytes())
    else:
        print(json.dumps(out, sort_keys=True, indent=2))
