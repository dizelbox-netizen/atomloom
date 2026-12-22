"""Check a genuine bsdcpio newc archive; optional local regeneration."""
import argparse
import base64
import csv
import hashlib
import io
import json
from pathlib import Path
import runpy
import subprocess
from tempfile import TemporaryDirectory


HERE = Path(__file__).resolve().parent
SHA = "2f6844436c97cc455d4c2c88ffb437f7871c68eaccd2eedee30017478806a988"


def constituents(data):
    """Independent read-only fixture oracle. Does not write member paths."""
    source = io.BytesIO(data)

    def align():
        padding = source.read(-source.tell() % 4)
        assert not any(padding)

    result = {}
    while True:
        assert source.read(6) == b"070701"
        fields = [int(source.read(8), 16) for i in range(13)]
        name = source.read(fields[11])
        assert name.endswith(b"\0")
        align()
        name = name[:-1].decode()
        if name == "TRAILER!!!":
            assert not fields[6] and not any(source.read())
            return result
        assert name not in result
        payload = source.read(fields[6])
        assert len(payload) == fields[6]
        result[name] = (fields[1] & 0o170000, payload)
        align()


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("cli", type=Path)
    p.add_argument("--cpio", type=Path)
    opts = p.parse_args()
    cli, flow = opts.cli.resolve(strict=True), HERE / "flow.loom"
    input_file = HERE / "input.json"
    inputs = json.loads(input_file.read_bytes())
    data = base64.b64decode(inputs["data"], validate=True)
    assert hashlib.sha256(data).hexdigest() == SHA
    members = constituents(data)
    assert list(members) == ["batch", "batch/stations.csv", "batch/blob.bin"]
    assert members["batch"] == (0o040000, b"")
    assert members["batch/blob.bin"] == (0o100000, b"\x00\xff\x80\x10\x00")
    if opts.cpio:
        regenerated = runpy.run_path(str(HERE / "capture.py"))["capture"](opts.cpio.resolve(strict=True))
        # Filesystem inode, ownership and clock metadata can differ between runs.
        assert constituents(regenerated) == members
    selected = members[inputs["path"]][1].decode()
    expected = {"manifest": selected, "rows": list(csv.DictReader(io.StringIO(selected)))}
    assert expected == json.loads((HERE / "expected.json").read_bytes())

    def invoke(*args, error=None):
        cp = subprocess.run([cli, *args], capture_output=True, timeout=10)
        if error:
            assert cp.returncode and not cp.stdout and json.loads(cp.stderr)["code"] == error
            return None
        assert cp.returncode == 0 and not cp.stderr, cp.stderr
        return cp.stdout

    with TemporaryDirectory(prefix="atomloom-check-cpio-") as temp:
        portable, broken = Path(temp) / "flow.json", Path(temp) / "broken.json"
        portable.write_bytes(invoke("compile-text", flow))
        a = invoke("run-text", flow, "--input", input_file)
        b = invoke("run", portable, "--input", input_file)
        assert a == b and json.loads(a) == expected
        broken.write_text(json.dumps({**inputs, "data": base64.b64encode(data + b"!").decode()}))
        invoke("run-text", flow, "--input", broken, error="invalid_input")
        invoke("run", portable, "--input", broken, error="invalid_input")
    print("Saved CPIO: independently verified real archive and exact text/portable parity.")


if __name__ == "__main__":
    main()
