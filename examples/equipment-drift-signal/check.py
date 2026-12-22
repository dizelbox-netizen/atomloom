"""Verify a synthetic equipment detector against unbounded Python integers."""
import json
from pathlib import Path
import random
import subprocess
import sys
import tempfile


def require(ok, diagnosis):
    if not ok:
        raise SystemExit(diagnosis)


def fixture(readings, target, allowance, threshold, start=-20):
    return {"samples":[{"at":start+i*3,"value":v} for i,v in enumerate(readings)],
            "target":target,"allowance":allowance,"threshold":threshold}


def oracle(data):
    up = down = 0
    for i, row in enumerate(data["samples"]):
        delta = row["value"] - data["target"]
        up = max(0, up + delta - data["allowance"])
        down = max(0, down - delta - data["allowance"])
        if max(up, down) >= data["threshold"]:
            return {"detected":{"signal":{"at":row["at"],"index":i,
                                         "direction":"up" if up > down else "down"}}}
    return {"detected":{"signal":None}}


def main():
    require(len(sys.argv) == 2, "usage: check.py /path/to/atomloom")
    binary = Path(sys.argv[1]).resolve(strict=True)
    root = Path(__file__).resolve().parent
    with tempfile.TemporaryDirectory(prefix="atomloom-equipment-drift-") as d:
        path = Path(d,"inputs.json")
        def native(*argv):
            return subprocess.run([binary,*argv],cwd=d,stdin=subprocess.DEVNULL,
                                  capture_output=True,timeout=15,check=False)
        p = native("compile-text",root/"flow.loom")
        require(p.returncode == 0 and json.loads(p.stdout) == json.loads((root/"flow.loom.json").read_bytes()),
                "Portable plan mismatch")
        data = [fixture([12,13,12],10,1,4),fixture([8,7,8],10,1,4),
                fixture([13,8,13,8],10,1,3),fixture([(1<<63)-1],-(1<<63),(1<<63)-1,(1<<63)-1,start=-(1<<63)),
                fixture([-(1<<63)],(1<<63)-1,(1<<63)-1,(1<<63)-1,start=(1<<63)-1)]
        rng = random.Random(139)
        data.extend(fixture([rng.randrange(-12,13) for _ in range(10)],
                            rng.randrange(-4,5), rng.randrange(0,8), rng.randrange(1,30))
                    for _ in range(12))
        for case in data:
            path.write_text(json.dumps(case),encoding="utf-8")
            for cmd, source in (("run-text","flow.loom"),("run","flow.loom.json")):
                r = native(cmd, root/source, "--input", path)
                require(r.returncode == 0 and not r.stderr and json.loads(r.stdout) == oracle(case),
                        "Native first signal disagrees with exact Python oracle")
        malformed = fixture([50,50],10,0,1)
        malformed["samples"][1]["at"] = malformed["samples"][0]["at"]
        path.write_text(json.dumps(malformed),encoding="utf-8")
        r = native("run-text",root/"flow.loom","--input",path)
        require(r.returncode and not r.stdout, "Malformed tail was hidden by an early signal")
    print("Equipment drift: exact two-sided first signal, signed extremes, and no hidden malformed tail verified.")


if __name__ == "__main__":
    main()
