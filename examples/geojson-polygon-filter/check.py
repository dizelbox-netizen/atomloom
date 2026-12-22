"""Independently generate/read a synthetic exact GeoJSON polygon fixture."""
from decimal import Decimal
import json
from pathlib import Path
import subprocess
import sys
import tempfile

E6 = [(-80000003, 12000001), (-79000001, 12000001),
      (-79000001, 13000002), (-80000003, 13000002)]


def require(condition, diagnosis):
    if not condition:
        raise SystemExit(diagnosis)


def main():
    require(len(sys.argv) == 2, "usage: check.py /absolute/path/to/atomloom")
    binary = Path(sys.argv[1]).resolve(strict=True)
    formula = Path(__file__).resolve().with_name("flow.loom")
    portable = formula.with_suffix(".loom.json")
    ring = E6 + E6[:1]
    numbers = ",".join("[" + ",".join(format(Decimal(x).scaleb(-6), "f") for x in pair)
                       + "]" for pair in ring)
    source = '{"coordinates":[[' + numbers + ']],"type":"Polygon"}'
    rows = [{"id": i, "lon_e6": x, "lat_e6": y} for i, x, y in
            (("edge", -80000003, 12500000), ("outside-one", -80000004, 12500000),
             ("inside", -79500000, 12500000), ("vertex", -79000001, 13000002),
             ("beyond", -79500000, 13000003))]
    with tempfile.TemporaryDirectory(prefix="atomloom-geojson-proof-") as d:
        input_path = Path(d, "input.json")
        input_path.write_text(json.dumps({"polygon_text": source, "samples": rows}), encoding="utf-8")

        def native(*args):
            return subprocess.run([binary, *args], cwd=d, stdin=subprocess.DEVNULL,
                                  capture_output=True, timeout=15, check=False)

        plan = native("compile-text", formula)
        require(plan.returncode == 0 and not plan.stderr and
                json.loads(plan.stdout) == json.loads(portable.read_bytes()),
                "Portable GeoJSON plan mismatch")
        outputs = []
        for cmd, path in (("run-text", formula), ("run", portable)):
            r = native(cmd, path, "--input", input_path)
            require(r.returncode == 0 and not r.stderr, "Native GeoJSON/filter run failed")
            outputs.append(json.loads(r.stdout))
        out = outputs[0]
        require(out == outputs[1] and out["accepted"] == [rows[i] for i in (0, 2, 3)]
                and out["polygon"] == [{"lon_e6": x, "lat_e6": y} for x, y in E6],
                "Coordinate units, filter boundaries or row order changed")
        observed = json.loads(out["canonical"], parse_float=Decimal)
        require(observed == {"type": "Polygon", "coordinates": [[[Decimal(x).scaleb(-6)
                    for x in pair] for pair in ring]]}, "Independent exact decimal readback disagrees")
        require(out["canonical"] == '{"type":"Polygon","coordinates":[[' + numbers + ']]}',
                "Canonical bytes disagreed")

        input_path.write_text(json.dumps({"polygon_text": source.replace("120000", "1200000", 1)
                                          .replace('"type":"Polygon"', '"type":"Polygon","note":"never-echo"'),
                                          "samples": rows}), encoding="utf-8")
        rejected = native("run-text", formula, "--input", input_path)
        require(rejected.returncode and not rejected.stdout and b"never-echo" not in rejected.stderr,
                "Unsupported input was accepted or echoed")
    print("GeoJSON polygon: exact microdegrees, stable local boundary filter, and canonical Decimal readback verified.")


if __name__ == "__main__":
    main()
