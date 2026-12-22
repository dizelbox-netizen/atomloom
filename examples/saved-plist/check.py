"""Check genuine saved XML plist with independent plistlib and both CLI formats."""
import argparse
import hashlib
import json
from pathlib import Path
import plistlib
import runpy
import subprocess
from tempfile import TemporaryDirectory


HERE = Path(__file__).resolve().parent
SHA = "1484449ddfd8fd91bffc3639e4adb0950c6ece2f8638f2f17248b1380e0462d3"


def exact(item):
    return json.dumps(item, sort_keys=True, ensure_ascii=False, separators=(",", ":"))


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("cli", type=Path)
    p.add_argument("--plutil", type=Path)
    args = p.parse_args()
    cli = args.cli.resolve(strict=True)
    flow, input_file = HERE / "flow.loom", HERE / "input.json"
    raw = json.loads(input_file.read_bytes())["text"].encode("utf-8")
    assert hashlib.sha256(raw).hexdigest() == SHA
    if args.plutil:
        capture = runpy.run_path(str(HERE / "capture.py"))["capture"]
        assert capture(args.plutil.resolve(strict=True)) == raw
    expected = {"config": plistlib.loads(raw)}
    assert exact(expected) == exact(json.loads((HERE / "expected.json").read_bytes()))
    assert expected["config"]["device"]["active"] is False
    assert type(expected["config"]["device"]["retry"]) is int
    assert expected["config"]["signed"] == [-(2**63), 2**63 - 1]

    def call(*argv):
        cp = subprocess.run([cli, *argv], capture_output=True, timeout=10)
        assert cp.returncode == 0 and not cp.stderr, cp.stderr
        return cp.stdout

    with TemporaryDirectory(prefix="atomloom-plist-portable-") as temp:
        portable = Path(temp) / "flow.json"
        portable.write_bytes(call("compile-text", flow))
        a = call("run-text", flow, "--input", input_file)
        b = call("run", portable, "--input", input_file)
        assert a == b
        assert exact(json.loads(a)) == exact(expected)
    print("Saved Apple XML plist: exact independent values, text/portable parity.")


if __name__ == "__main__":
    main()
