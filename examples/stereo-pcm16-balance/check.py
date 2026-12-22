"""Independent stdlib WAV fixture writer and exact integer oracle."""
import base64
import io
import json
import struct
import subprocess
import sys
import wave
from pathlib import Path
from tempfile import TemporaryDirectory

EXAMPLE = Path(__file__).resolve().parent
FRAMES = [(-32768, 32767), (32767, 32767), (1000, -1000), (0, 0), (0, 500)]


def wav(frames, channels=2):
    out = io.BytesIO()
    with wave.open(out, "wb") as f:
        f.setparams((channels, 2, 48000, 0, "NONE", "not compressed"))
        f.writeframes(struct.pack("<" + "h" * (len(frames) * channels), *(n for frame in frames for n in frame)))
    return base64.b64encode(out.getvalue()).decode("ascii")


def expected(frames, width):
    def stats(values):
        return {"peak_abs": max(map(abs, values)), "sum_squares": sum(v**2 for v in values),
                "negative_full_scale_count": values.count(-32768), "positive_full_scale_count": values.count(32767)}

    windows = []
    for start in range(0, len(frames), width):
        block = frames[start:start+width]
        windows.append({"start_frame": start, "end_frame": start+len(block),
                        "channels": [stats(values) for values in zip(*block)],
                        "sum_signal_squares": sum(sum(frame)**2 for frame in block)})
    return {"format": {"channels": 2, "rate_hz": 48000, "frames": len(frames), "bits_per_sample": 16},
            "windows": windows}


def check_loom(tool):
    with TemporaryDirectory(prefix="atomloom-stereo-balance-") as scratch:
        directory = Path(scratch)
        source = EXAMPLE / "flow.loom"
        portable = directory / "portable.json"
        inputs = directory / "input.json"

        def native(*args):
            return subprocess.run([tool, *args], cwd=directory, capture_output=True, timeout=10)

        portable.write_bytes(subprocess.check_output([tool, "compile-text", source], cwd=directory, timeout=10))
        sample = {"data": wav(FRAMES), "window_frames": 2}
        assert json.loads((EXAMPLE/"input.json").read_bytes()) == sample
        oracle = expected(FRAMES, 2)
        assert [r["sum_signal_squares"] for r in oracle["windows"]] == [4294705157, 0, 250000]
        assert json.loads((EXAMPLE/"expected.json").read_bytes()) == oracle

        def check(data, want=None, error=None):
            inputs.write_text(json.dumps(data), encoding="utf-8")
            a = native("run-text", source, "--input", inputs)
            b = native("run", portable, "--input", inputs)
            if error:
                assert a.returncode and b.returncode and not a.stdout and not b.stdout
                assert json.loads(a.stderr)["code"] == json.loads(b.stderr)["code"] == error
            else:
                assert a.returncode == b.returncode == 0 and a.stdout == b.stdout
                assert json.loads(a.stdout) == want

        check(sample, oracle)
        check({"data": wav([]), "window_frames": 2}, expected([], 2))
        check({"data": wav([(0,)], 1), "window_frames": 2}, error="invalid_input")
        check({"data": wav([(0, 0)] * 4097), "window_frames": 1}, error="limit")
    print("Stereo WAV: independent wave writer and exact integer oracle match text/portable native outputs.")


if __name__ == "__main__":
    check_loom(Path(sys.argv[1]).resolve(strict=True))
