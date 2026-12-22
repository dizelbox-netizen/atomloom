import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent

def main(tool, target):
    def call(text):
        target.write_text(json.dumps({"text": text}), encoding="utf-8")
        return subprocess.run([tool, "run-text", HERE / "samples.loom", "--input", target],
                              capture_output=True, timeout=5)
    r = call('# TYPE press gauge\npress{unit="Pa"} 9007199254740993.001 9223372036854775807\npress{unit="kPa"} -0.00\n')
    assert r.returncode == 0 and not r.stderr and json.loads(r.stdout) == {"count": 2, "samples": [
        {"metric": "press", "labels": {"unit": "Pa"}, "value": "9007199254740993.001",
         "timestamp_ms": 9223372036854775807},
        {"metric": "press", "labels": {"unit": "kPa"}, "value": "-0.00", "timestamp_ms": None}]}
    r = call('press 1\npress 2\n')
    assert r.returncode == 1 and not r.stdout and json.loads(r.stderr)["code"] == "invalid_input"

if __name__ == "__main__":
    with TemporaryDirectory(prefix="atomloom-saved-metrics-") as tmp:
        main(Path(sys.argv[1]).resolve(strict=True), Path(tmp) / "input.json")
    print("Saved telemetry: exact lexical decimal and MaxInt64, absent timestamp, duplicate refusal.")
