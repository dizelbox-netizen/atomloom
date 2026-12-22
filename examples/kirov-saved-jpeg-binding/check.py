"""Check one exact source-qualified binding with invented saved cards."""
import base64
from copy import deepcopy
import hashlib
import json
from pathlib import Path
import runpy
import struct
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parent
CLI, EXAMPLES = map(lambda arg: Path(arg).resolve(), sys.argv[1:3])
JPEG = Path(sys.argv[3]).resolve() if len(sys.argv) == 4 else EXAMPLES / "saved-jpeg-thumbnail/input.json"
SOURCE, PORTABLE = ROOT / "flow.loom", ROOT / "flow.loom.json"
A, B = "m2bomber:00000000000000000061", "mirkvartir:00000000000000000061"


def run(*args, refuse=False):
    p = subprocess.run([CLI, *args], capture_output=True, timeout=10, check=False)
    if refuse:
        assert p.returncode != 0 and not p.stdout, p
        assert json.loads(p.stderr)["code"] in {"invalid_input", "conflict"}, p
        assert b"synthetic-thumbnail" not in p.stderr, p
        return
    assert p.returncode == 0 and not p.stderr, p
    return p.stdout


stock = json.loads((EXAMPLES / "kirov-saved-card-batch/kirov-saved-card-batch.workspace.json").read_bytes())
assert runpy.run_path(str(ROOT / "emit.py"))["build"](stock["formula"]) == SOURCE.read_text()
assert run("compile-text", SOURCE) == PORTABLE.read_bytes()
capture_raw = (EXAMPLES / "kirov-current-photo-pair/capture.json").read_bytes()
assert hashlib.sha256(capture_raw).hexdigest() == "1864807d6f5abfb340d45b399e5dd597fb43d597bb2ee7e092444f5a13af617b"
initial = json.loads(capture_raw)
original_jpeg = json.loads(JPEG.read_bytes())["jpeg_bytes"]
sample_raw = (ROOT / "input.json").read_bytes()
assert hashlib.sha256(sample_raw).hexdigest() == "37cffdbe6b027aa5646585447154bbf457dd1e9435e594ce4c313c567a95cda3"
sample = json.loads(sample_raw)
assert sample == {
    "cards": initial["cards"], "polygon": initial["polygon"],
    "listing_id": A, "jpeg_data": original_jpeg,
}
workspace = json.loads((ROOT / "workspace.json").read_bytes())
assert workspace["formula"] == SOURCE.read_text()
assert workspace["inputs"] == (ROOT / "input.json").read_text()
plan = json.loads(run("check-workspace", ROOT / "workspace.json"))["plan_hash"]
raw = run("run-text", SOURCE, "--input", ROOT / "input.json")
assert raw == run("run-workspace", ROOT / "workspace.json", "--expect-plan", plan)

with tempfile.TemporaryDirectory(prefix="atomloom-kirov-jpeg-binding-") as d:
    f = Path(d) / "input.json"

    def apply(inp, refuse=False):
        f.write_text(json.dumps(inp), encoding="utf-8")
        one = run("run-text", SOURCE, "--input", f, refuse=refuse)
        assert one == run("run", PORTABLE, "--input", f, refuse=refuse)
        if not refuse:
            assert original_jpeg.encode() not in one
            return json.loads(one)

    def expect(output, chosen):
        target_source = chosen.split(":")[0]
        assert set(output) == {"attachment", "verified_listing"}
        assert set(output["attachment"]) == {"id", "thumbnail"}
        assert output["attachment"]["id"] == chosen
        assert output["verified_listing"] == [{"id": chosen, "source": target_source}]
        receipt = output["attachment"]["thumbnail"]
        png = base64.b64decode(receipt["png"], validate=True)
        assert struct.unpack(">II", png[16:24]) == (10, 18)
        assert receipt["exif_orientation"] == 6
        assert hashlib.sha256(base64.b64decode(original_jpeg)).hexdigest() == receipt["source_sha256"]
        assert hashlib.sha256(png).hexdigest() == receipt["png_sha256"] != receipt["source_sha256"]
        assert (B if chosen == A else A) not in json.dumps(output)
        return receipt

    a = expect(apply(sample), A)
    b = expect(apply(dict(sample, listing_id=B)), B)
    # The association comes only from the explicit requested ID. Equal local
    # bytes supplied in a separate invocation do not infer the other identity.
    assert a == b
    for unknown in ("00000000000000000061", "foreign:00000000000000000061", "mirkvartir:00000000000000000062", "M2BOMBER:00000000000000000061"):
        apply(dict(sample, listing_id=unknown), refuse=True)
    apply(dict(sample, listing_id=B, cards=sample["cards"][:1]), refuse=True)
    apply(dict(sample, jpeg_data="not-a-jpeg"), refuse=True)

    inactive = deepcopy(sample)
    inactive["listing_id"] = B
    inactive["cards"][1]["html"] = inactive["cards"][1]["html"].replace(
        "https://schema.org/InStock", "https://schema.org/OutOfStock")
    assert inactive["cards"][1]["html"] != sample["cards"][1]["html"]
    apply(inactive, refuse=True)

    outside = deepcopy(sample)
    outside["listing_id"] = B
    outside["cards"][1]["html"] = outside["cards"][1]["html"].replace(
        '"latitude":"0.2"', '"latitude":"0.5"', 1)
    assert outside["cards"][1]["html"] != sample["cards"][1]["html"]
    apply(outside, refuse=True)
    apply(dict(sample, cards=sample["cards"] + [sample["cards"][0]]), refuse=True)

print("Saved JPEG binding: equal raw numbers remain source-isolated; only a current in-scope positive listing gets an explicitly supplied PNG; text/JSON/Workspace parity.")
