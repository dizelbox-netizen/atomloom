"""Verify exact local source and thumbnail bytes, geometry and CLI parity."""
import base64
import hashlib
import json
from pathlib import Path
import struct
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parent
CLI = Path(sys.argv[1]).resolve()
FLOW, PORTABLE, SOURCE = ROOT / "flow.loom", ROOT / "flow.loom.json", ROOT / "source.jpg"


def run(*args, invalid=False):
    result = subprocess.run([CLI, *args], capture_output=True, timeout=10, check=False)
    if invalid:
        assert result.returncode != 0 and not result.stdout, result
        assert json.loads(result.stderr)["code"] == "invalid_input", result
        assert b"owned-synthetic-thumbnail" not in result.stderr, result
        return
    assert result.returncode == 0 and not result.stderr, result
    return result.stdout


assert run("compile-text", FLOW) == PORTABLE.read_bytes()
sample = ROOT / "input.json"
source = SOURCE.read_bytes()
values = json.loads(sample.read_bytes())
assert base64.b64decode(values["jpeg_bytes"], validate=True) == source
native = run("run-text", FLOW, "--input", sample)
assert native == run("run", PORTABLE, "--input", sample)
receipt = json.loads(native)["thumbnail"]
assert set(receipt) == {"png", "source_sha256", "png_sha256",
                        "stored_width", "stored_height", "width", "height", "exif_orientation"}
assert (receipt["stored_width"], receipt["stored_height"], receipt["exif_orientation"]) == (18, 10, 6)
assert (receipt["width"], receipt["height"]) == (5, 10)
png = base64.b64decode(receipt["png"], validate=True)
assert receipt["source_sha256"] == hashlib.sha256(source).hexdigest()
assert receipt["png_sha256"] == hashlib.sha256(png).hexdigest()
assert png.startswith(b"\x89PNG\r\n\x1a\n")
assert struct.unpack(">II", png[16:24]) == (5, 10)
assert b"owned-synthetic-thumbnail" not in png and b"Exif" not in png
with tempfile.TemporaryDirectory(prefix="atomloom-jpeg-thumb-") as temp:
    bad = Path(temp) / "input.json"
    for raw in (source[:-2], source + b"appended", source + source):
        bad.write_text(
            json.dumps(dict(values, jpeg_bytes=base64.b64encode(raw).decode())), encoding="utf-8")
        run("run-text", FLOW, "--input", bad, invalid=True)
        run("run", PORTABLE, "--input", bad, invalid=True)
print("JPEG thumbnail: exact input/output hashes, orientation 6, small opaque PNG, both CLI formats agree.")
