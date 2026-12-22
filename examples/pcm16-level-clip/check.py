"""Use Python's independent WAV implementation to check this stock composition."""
from base64 import b64decode, b64encode
import io
import json
from pathlib import Path
import runpy
import struct
import subprocess
import sys
from tempfile import TemporaryDirectory
import wave

HERE = Path(__file__).resolve().parent
FRAMES = [(0, 0), (0, 0), (-32768, 32767), (3, -4), (-5, 0)]


def check(cli, work, pcm):
    p = work / "input.json"
    flow = HERE / "flow.loom"
    data = b64encode(pcm(FRAMES, 2, 48000)).decode("ascii")
    def call(*args, fail=False):
        r = subprocess.run([cli, *args], capture_output=True, timeout=10)
        if fail:
            if r.returncode != 1 or r.stdout:
                raise SystemExit("Expected refusal without clip")
        elif r.returncode or r.stderr:
            raise SystemExit("Unexpected stock window/clip failure")
        return r.stdout
    def put(threshold):
        p.write_text(json.dumps({"data": data, "window_frames": 2, "threshold": threshold}))
    put(100)
    raw = call("run-text", flow, "--input", p)
    result = json.loads(raw)
    levels = []
    for i in range(0, len(FRAMES), 2):
        samples = [x for frame in FRAMES[i:i + 2] for x in frame]
        levels.append({"start_frame": i, "end_frame": min(i + 2, len(FRAMES)),
                       "sample_count": len(samples), "sum_squares": sum(x*x for x in samples),
                       "peak_abs": max(map(abs, samples))})
    if result["levels"] != levels or result["selected"] != levels[1]:
        raise SystemExit("Exact current windows or original frame span differ")
    if [row["peak_abs"] for row in levels] != [0, 32768, 5]:
        raise SystemExit("Silent, signed saturated and partial-tail cases missing")
    clip = b64decode(result["clip_base64"], validate=True)
    if clip != pcm(FRAMES[2:4], 2, 48000):
        raise SystemExit("Exact clip differs from independently produced WAV bytes")
    with wave.open(io.BytesIO(clip), "rb") as reader:
        if reader.getnframes() != 2 or struct.unpack("<hhhh", reader.readframes(2)) != (-32768, 32767, 3, -4):
            raise SystemExit("Independent reader got wrong signed frames")
    compiled = work / "flow.json"
    compiled.write_bytes(call("compile-text", flow))
    if call("run", compiled, "--input", p) != raw:
        raise SystemExit("Portable and text results differ")
    put(32768)
    call("run-text", flow, "--input", p, fail=True)


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    pcm = runpy.run_path(str(HERE.parent / "local-pcm16-excerpt" / "check.py"))["pcm"]
    with TemporaryDirectory(prefix="atomloom-pcm-window-") as tmp:
        check(Path(sys.argv[1]).resolve(strict=True), Path(tmp), pcm)
    print("PCM16 levels: silent window, saturated signs, partial tail, exact selected original-frame clip.")
