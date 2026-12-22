"""Offline axis audit with independent Decimal/ElementTree fixture and oracle."""
from decimal import Decimal
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
import xml.etree.ElementTree as ET

LON, LAT = "12.345678", "45.678901"
NS = "http://www.topografix.com/GPX/1/1"
ET.register_namespace("", NS)
ROOT = Path(__file__).resolve().parent
EMPTY = {"geojson_differences": [], "gpx_differences": [], "geojson_inside": 1, "gpx_inside": 1}


def e6(raw):
    return int(Decimal(raw) * Decimal(1_000_000))


def feature(x, y):
    return ('{"type":"FeatureCollection","features":[{"type":"Feature","id":"control-01",'
            '"geometry":{"type":"Point","coordinates":[' + x + ',' + y + ']},"properties":null}]}')


def gpx(x, y):
    def q(tag):
        return f"{{{NS}}}{tag}"
    root = ET.Element(q("gpx"), version="1.1", creator="Synthetic axis control")
    segment = ET.SubElement(ET.SubElement(root, q("trk")), q("trkseg"))
    point = ET.SubElement(segment, q("trkpt"), lat=y)
    if x is not None:
        point.set("lon", x)
    return ET.tostring(root, encoding="unicode")


def synthetic_inputs():
    x, y = e6(LON), e6(LAT)
    ring = [{"lon_e6": x + dx, "lat_e6": y + dy}
            for dx, dy in [(-2, -3), (2, -3), (2, 3), (-2, 3)]]
    # Independent control roster is declared in source x/y, not read from a
    # modified test input or AtomLoom output.
    return {"geojson_text": feature(LON, LAT), "gpx_text": gpx(LON, LAT),
            "expected_geojson": [{"id": "control-01", "lon_e6": x, "lat_e6": y}],
            "expected_gpx": [{"track": 1, "segment": 1, "index": 1, "lon_e6": x, "lat_e6": y}],
            "polygon": ring}


def verify(cli):
    sample = synthetic_inputs()
    assert json.loads((ROOT / "input.json").read_bytes()) == sample
    assert json.loads((ROOT / "expected.json").read_bytes()) == EMPTY
    coords = json.loads(sample["geojson_text"], parse_float=Decimal)["features"][0]["geometry"]["coordinates"]
    native = ET.fromstring(sample["gpx_text"]).find(".//{" + NS + "}trkpt")
    assert coords == [Decimal(native.get("lon")), Decimal(native.get("lat"))] == [Decimal(LON), Decimal(LAT)]
    with TemporaryDirectory(prefix="atomloom-geo-axis-oracle-") as tmp:
        req = Path(tmp) / "input.json"
        src, portable = ROOT / "flow.loom", ROOT / "flow.loom.json"

        def run(*args):
            return subprocess.run([cli, *args], cwd=tmp, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=10)

        compiled = run("compile-text", src)
        assert compiled.returncode == 0 and not compiled.stderr and compiled.stdout == portable.read_bytes()

        def check(inputs, expected=None):
            req.write_text(json.dumps(inputs), encoding="utf-8")
            a, b = run("run-text", src, "--input", req), run("run", portable, "--input", req)
            if expected is None:
                assert a.returncode == b.returncode == 1 and not a.stdout and not b.stdout
            else:
                assert a.returncode == b.returncode == 0, (a.stderr, b.stderr)
                assert a.stdout == b.stdout and json.loads(a.stdout) == expected, a.stdout

        check(sample, EMPTY)
        good = sample["expected_geojson"][0]
        swapped = {**good, "lon_e6": e6(LAT), "lat_e6": e6(LON)}
        check(dict(sample, geojson_text=feature(LAT, LON)), {
            **EMPTY, "geojson_inside": 0,
            "geojson_differences": [{"row": good, "before": 1, "after": 0, "delta": -1},
                                    {"row": swapped, "before": 0, "after": 1, "delta": 1}],
        })
        good_gpx = sample["expected_gpx"][0]
        swapped_gpx = {**good_gpx, "lon_e6": e6(LAT), "lat_e6": e6(LON)}
        check(dict(sample, gpx_text=gpx(LAT, LON)), {
            **EMPTY, "gpx_inside": 0,
            "gpx_differences": [{"row": good_gpx, "before": 1, "after": 0, "delta": -1},
                                {"row": swapped_gpx, "before": 0, "after": 1, "delta": 1}],
        })
        check(dict(sample, geojson_text='{"type":"FeatureCollection","features":[]}'), {
            **EMPTY, "geojson_inside": 0,
            "geojson_differences": [{"row": good, "before": 1, "after": 0, "delta": -1}],
        })
        check(dict(sample, expected_geojson=[good, good]), {
            **EMPTY, "geojson_differences": [{"row": good, "before": 2, "after": 1, "delta": -1}],
        })
        check(dict(sample, gpx_text=gpx(None, LAT)))  # Missing named longitude is not a default.
        check(dict(sample, geojson_text=feature("12.3456789", LAT)))  # Never silently round.
        check({k: v for k, v in sample.items() if k != "polygon"})
    print("Point controls: stock text/portable parity, in-range swaps detected, no defaults or rounding.")


if __name__ == "__main__":
    if len(sys.argv) != 2 or not Path(sys.argv[1]).is_absolute():
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    verify(Path(sys.argv[1]).resolve(strict=True))
