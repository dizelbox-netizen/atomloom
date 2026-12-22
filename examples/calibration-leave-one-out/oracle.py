"""Independent exact-rational oracle for small synthetic input."""
from fractions import Fraction
from itertools import combinations
import json
from pathlib import Path
from statistics import median
import sys


def slopes(points):
    n = len(points)
    mean_x = Fraction(sum(x for x, _ in points), n)
    mean_y = Fraction(sum(y for _, y in points), n)
    return (
        median(Fraction(b-y, a-x) for (x, y), (a, b) in combinations(points, 2)),
        sum((x-mean_x)*(y-mean_y) for x, y in points) /
        sum((x-mean_x)**2 for x, _ in points),
    )


def exact(points):
    def dto(value):
        return dict(numerator=str(value.numerator), denominator=str(value.denominator))
    robust, ordinary = slopes(points)
    return dict(robust_slope=dto(robust), ordinary_slope=dto(ordinary))


def oracle(data):
    assert set(data) == {"measurements"}
    rows = data["measurements"]
    assert isinstance(rows, list) and 3 <= len(rows) <= 16
    assert all(isinstance(r, dict) and set(r) == {"tick", "reading"} and
               all(type(v) is int and -(1 << 63) <= v < (1 << 63) for v in r.values()) for r in rows)
    points = [(r["tick"], r["reading"]) for r in rows]
    assert len({x for x, _ in points}) == len(points)
    return dict(exact(points), omitted=[
        dict(omitted_tick=x, **exact(points[:i]+points[i+1:]))
        for i, (x, _) in enumerate(points)
    ])


if __name__ == "__main__":
    expected = oracle(json.loads(Path(sys.argv[1]).read_bytes()))
    if len(sys.argv) == 3:
        assert json.loads(Path(sys.argv[2]).read_bytes()) == expected
    else:
        print(json.dumps(expected, indent=2, sort_keys=True))
