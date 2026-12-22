"""Compare exact stock classifications with an independent rectangular grid oracle."""
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent

def rect(x0, y0, x1, y1, reverse=False):
    p = [{"lon_e6": x, "lat_e6": y} for x,y in [(x0,y0),(x1,y0),(x1,y1),(x0,y1)]]
    return list(reversed(p)) if reverse else p

def check(cli, temp):
    areas = [{"id": "west", "outer": rect(0,0,10,10), "holes": [rect(2,2,6,6,True)]},
             {"id": "east", "outer": rect(4,0,14,10,True), "holes": []}]
    candidates = [{"id": f"pt{n}", "lon_e6": x, "lat_e6": y} for n,(x,y) in enumerate(
        (x,y) for y in range(11,-2,-1) for x in range(-1,16))]
    candidates.extend([candidates[0], candidates[17]])  # Original rows/order and repeats survive.
    def expected(row):
        x, y = row["lon_e6"], row["lat_e6"]
        a = 0 <= x <= 10 and 0 <= y <= 10
        b = 4 <= x <= 14 and 0 <= y <= 10
        h = 2 <= x <= 6 and 2 <= y <= 6
        return {"row": row, "matched_areas": (["west"] if a and not h else []) + (["east"] if b else []),
                "excluded_by_holes": ["west"] if a and h else []}
    source, flow = temp / "input.json", HERE / "flow.loom"
    fixture = {"areas": areas, "candidates": candidates}
    def call(*args, refusal=False):
        r = subprocess.run([cli, *args], capture_output=True, timeout=10)
        if refusal:
            if r.returncode != 1 or r.stdout or json.loads(r.stderr)["code"] != "invalid_input":
                raise SystemExit("Expected closed refusal")
        elif r.returncode or r.stderr:
            raise SystemExit("Unexpected stock failure")
        return r.stdout
    args = ("run-text", flow, "--input", source)
    source.write_text(json.dumps(fixture))
    reference = call(*args)
    if json.loads(reference) != {"classifications": [expected(p) for p in candidates], "inspected": len(candidates)}:
        raise SystemExit("Independent inclusive rectangle oracle differs")
    compact = temp / "portable.json"
    compact.write_bytes(call("compile-text", flow))
    if call("run", compact, "--input", source) != reference:
        raise SystemExit("Portable and Loom results differ")
    # A later malformed candidate/area cannot make earlier results observable.
    source.write_text(json.dumps({**fixture, "candidates": candidates + [{"lon_e6": 0, "lat_e6": "1"}]}))
    call(*args, refusal=True)
    source.write_text(json.dumps({**fixture, "areas": areas + [
        {"id": "ambiguous", "outer": rect(-90000000,0,90000000,10), "holes": []},
    ]}))
    call(*args, refusal=True)

if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    with TemporaryDirectory(prefix="atomloom-geo-areas-") as tmp:
        check(Path(sys.argv[1]).resolve(strict=True), Path(tmp))
    print("Area classification: 223 independently checked rows, exact corners, overlap and exclusions.")
