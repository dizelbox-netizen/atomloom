"""Standalone small exact oracle: enumerate candidate buckets, intersect sets."""
import json

M = 1 << 63


def split(rows, origin, width):
    if not 1 <= width < M or len(rows) > 128:
        raise ValueError
    ids = set()
    out = []
    for r in rows:
        assert set(r) == {"id", "start", "end"}
        key, a, b = (r[k] for k in ("id", "start", "end"))
        assert isinstance(key, str) and 0 < len(key.encode()) <= 128 and key not in ids
        assert type(a) is type(b) is int and -M <= a < b < M
        ids.add(key)
        first = (a-origin)//width
        stop = (b-1-origin)//width + 1
        if len(out)+stop-first > 2048:
            raise ValueError
        for k in range(first, stop):
            x, y = origin+k*width, origin+(k+1)*width
            if x < -M or y >= M:
                raise ValueError
            start, end = max(a, x), min(b, y)
            out.append(dict(id=key, bucket_start=x, start=start, end=end, duration=end-start))
    return out


if __name__ == "__main__":
    def row(key, a, b):
        return dict(id=key, start=a, end=b)

    for rows, origin, width in [
        ([row("z", -3, 8), row("a", 0, 5)], 0, 5),
        ([row("a", -4, 2)], 2, 5),
        ([row("a", M-2, M-1)], -M, 1),
        ([row("a", -M, -1)], -M, M-1),
        ([], 0, 5),
    ]:
        output = split(rows, origin, width)
        assert all(sum(f["duration"] for f in output if f["id"] == r["id"]) == r["end"]-r["start"]
                   for r in rows)
        print(json.dumps(dict(input=dict(rows=rows, origin=origin, width=width), expected=output)))
