"""Offline head-to-head GPX output parity with a separately computed oracle."""
from decimal import Decimal
import json
import math
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
import xml.etree.ElementTree as ET

NS = "http://www.topografix.com/GPX/1/1"
ET.register_namespace("", NS)


def tag(name):
    return "{" + NS + "}" + name


def synthetic(tracks):
    root = ET.Element(tag("gpx"), version="1.1", creator="Synthetic TRANSFORM comparison")
    for segments in tracks:
        track = ET.SubElement(root, tag("trk"))
        for points in segments:
            segment = ET.SubElement(track, tag("trkseg"))
            for lat, lon, *times in points:
                pt = ET.SubElement(segment, tag("trkpt"), lat=lat, lon=lon)
                if times:
                    ET.SubElement(pt, tag("time")).text = times[0]
    return ET.tostring(root, encoding="unicode")


def haversine(a, b):
    p, q, r, s = [math.radians(float(v)) for v in (*a, *b)]
    longitude_delta = math.remainder(s - q, math.tau)
    square = math.sin((r - p) / 2)**2 + math.cos(p) * math.cos(r) * math.sin(longitude_delta / 2)**2
    return math.floor(2 * 6_371_000 * math.asin(math.sqrt(min(1, max(0, square)))) + 0.5)


def expected(text):
    out = []
    for t, track in enumerate(ET.fromstring(text).findall(tag("trk")), 1):
        for s, segment in enumerate(track.findall(tag("trkseg")), 1):
            points = [(Decimal(p.attrib["lat"]), Decimal(p.attrib["lon"])) for p in segment.findall(tag("trkpt"))]
            if points:
                out.append({"track": t, "segment": s, "point_count": len(points),
                            "length_m": sum(haversine(a, b) for a, b in zip(points, points[1:]))})
    return {"segments": out}


def main(tool, original):
    new = Path(__file__).resolve().with_name("flow.loom")
    sample = synthetic([
        [[], [("0", "0", "2025-02-02T00:00:00Z"), ("0", "1", "2025-02-01T00:00:00Z"), ("0", "1")],
         [("66", "33")]],
        [],
        [[("0", "179.999"), ("0", "-179.999"), ("0", "-179.998")]],
    ])
    assert expected(sample) == {"segments": [
        {"track": 1, "segment": 2, "point_count": 3, "length_m": 111195},
        {"track": 1, "segment": 3, "point_count": 1, "length_m": 0},
        {"track": 3, "segment": 1, "point_count": 3, "length_m": 333},
    ]}
    antipodes = synthetic([[[("0", "0"), ("0", "-180")]]])
    assert expected(antipodes)["segments"][0]["length_m"] == 20015087
    with TemporaryDirectory(prefix="atomloom-gpx-transform-") as tmp:
        scratch = Path(tmp)

        def call(*args):
            return subprocess.run([tool, *args], cwd=scratch, capture_output=True, timeout=15)

        def valid(*args):
            p = call(*args)
            if p.returncode != 0 or p.stderr:
                raise RuntimeError(f"Unexpected native failure: {args[0]}")
            return p.stdout

        request = scratch / "input.json"
        modes = []
        for label, source, step_count in (("map", original, 20), ("transform", new, 11)):
            portable = scratch / (label + ".json")
            raw = valid("compile-text", source)
            portable.write_bytes(raw)
            assert len(json.loads(raw)["entry"]["steps"]) == step_count
            assert valid("contract-text", source) == valid("contract", portable)
            modes.extend((("run-text", source), ("run", portable)))

        def verify(text, error=None, node=None):
            request.write_text(json.dumps({"text": text}), encoding="utf-8")
            if error is None:
                outs = [valid(mode, source, "--input", request) for mode, source in modes]
                assert all(x == outs[0] for x in outs) and json.loads(outs[0]) == expected(text)
            else:
                for mode, source in modes:
                    p = call(mode, source, "--input", request)
                    assert p.returncode == 1 and not p.stdout
                    report = json.loads(p.stderr)
                    assert report["code"] == error and (node is None or report.get("node") == node)
                    assert b"invalid-coordinate-witness" not in p.stderr

        verify(sample)
        verify(antipodes)
        verify(synthetic([[], [[], []]]))
        verify(synthetic([[[] for _ in range(511)] + [[("0", "0"), ("0", "1")]]]))
        verify(synthetic([[[] for _ in range(510)] + [[("0", "0")]], [[("20", "30"), ("20.001", "30.003")]]]))
        verify(synthetic([[[("0", "0")] * 128]]))
        verify(synthetic([[[("0", "0")] * 129]]), error="invalid_input", node="bounded_points")
        verify(synthetic([[[("0", "0"), ("invalid-coordinate-witness", "0")]]]), error="invalid_input")
    print("GPX segment summary: MAP 20 → TRANSFORM 11 entry steps; 6 fresh positive and 2 refused inputs in both formats.")


if __name__ == "__main__":
    if len(sys.argv) != 3:
        raise SystemExit("usage: check.py BUILT_ATOMLOOM examples/saved-gpx-segment-summary/flow.loom")
    main(Path(sys.argv[1]).resolve(strict=True), Path(sys.argv[2]).resolve(strict=True))
