"""Compose strict GeoJSON import/filter/export and check independent decimals."""
from decimal import Decimal
import json
from pathlib import Path
import subprocess
import sys
import tempfile


def number(value):
    return format(Decimal(value).scaleb(-6), "f")


def pair(x, y):
    return "[" + number(x) + "," + number(y) + "]"


def require(ok, message):
    if not ok:
        raise SystemExit(message)


def feature(identifier, x, y, properties):
    return ('{"id":' + json.dumps(identifier) + ',"properties":' + json.dumps(properties)
            + ',"type":"Feature","geometry":{"coordinates":' + pair(x, y) + ',"type":"Point"}}')


def collection(features):
    return '{"features":[' + ",".join(features) + '],"type":"FeatureCollection"}'


def main():
    require(len(sys.argv) == 2, "usage: check.py /absolute/path/to/atomloom")
    binary = Path(sys.argv[1]).resolve(strict=True)
    formula = Path(__file__).with_name("flow.loom").resolve()
    portable = formula.with_suffix(".loom.json")
    ring = [(-80000003,12000001),(-79000001,12000001),(-79000001,13000002),
            (-80000003,13000002),(-80000003,12000001)]
    poly = '{"type":"Polygon","coordinates":[[' + ",".join(pair(*p) for p in ring) + ']]}'
    cases = [("00042",-80000003,12500000,None),("miss",-80000004,12500000,{}),
             ("A-point",-79500000,12500001,{}),("a-point",-79000001,13000002,None)]
    accepted = [cases[0],cases[2],cases[3]]
    point_text = collection([feature(*p) for p in cases])
    with tempfile.TemporaryDirectory(prefix="atomloom-geojson-points-proof-") as folder:
        bindings = Path(folder, "input.json")
        def call(*args):
            return subprocess.run([binary,*args], cwd=folder, stdin=subprocess.DEVNULL,
                                  capture_output=True, timeout=15, check=False)
        p = call("compile-text", formula)
        require(p.returncode == 0 and json.loads(p.stdout) == json.loads(portable.read_bytes()),
                "Portable plan mismatched")
        def check(source, selected):
            bindings.write_text(json.dumps({"points_text":source,"polygon_text":poly}), encoding="utf-8")
            expected_rows = [{"id":i,"lon_e6":x,"lat_e6":y,"properties":m} for i,x,y,m in selected]
            expected = json.loads(collection([feature(*p) for p in selected]), parse_float=Decimal)
            results = []
            for argv in (("run-text",formula),("run",portable)):
                got = call(*argv,"--input",bindings)
                require(got.returncode == 0 and not got.stderr,"Native Point filter failed")
                decoded = json.loads(got.stdout)
                require(decoded["selected"] == expected_rows and
                        json.loads(decoded["collection"],parse_float=Decimal) == expected,
                        "Exact ID/property marker, microdegrees, boundary or order mismatched")
                results.append(decoded)
            require(results[0] == results[1], "Native text and portable output mismatched")
        check(point_text,accepted)
        check(collection([]),[])
        for bad in (collection([feature(*cases[0]),feature(*cases[0])]),
                    collection([feature("not-exported",0,0,{"marked":"never-echo"})])):
            bindings.write_text(json.dumps({"points_text":bad,"polygon_text":poly}),encoding="utf-8")
            out = call("run-text",formula,"--input",bindings)
            require(out.returncode and not out.stdout and b"never-echo" not in out.stderr,
                    "Unsuitable Point source accepted or echoed")
    print("GeoJSON Point collection: exact ID, microdegrees, null/empty and filter order verified.")


if __name__ == "__main__":
    main()
